package connect

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/2SSK/pgterm/internal/config"
)

// sshServer is a bastion for tests: it accepts one client key and forwards
// direct-tcpip channels, as sshd does for ssh -L. It counts the channels.
type sshServer struct {
	addr     string
	hostKey  ssh.PublicKey
	forwards atomic.Int32
}

func startSSH(t *testing.T, clientKey ssh.PublicKey) *sshServer {
	t.Helper()
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if string(k.Marshal()) != string(clientKey.Marshal()) {
			return nil, errors.New("unknown key")
		}
		return nil, nil
	}}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	srv := &sshServer{addr: ln.Addr().String(), hostKey: hostSigner.PublicKey()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serve(c, cfg)
		}
	}()
	return srv
}

func (s *sshServer) serve(c net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "direct-tcpip" {
			_ = nc.Reject(ssh.UnknownChannelType, "only forwarding")
			continue
		}
		var to struct {
			Host     string
			Port     uint32
			OrigHost string
			OrigPort uint32
		}
		if err := ssh.Unmarshal(nc.ExtraData(), &to); err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		target, err := net.Dial("tcp", net.JoinHostPort(to.Host, strconv.Itoa(int(to.Port))))
		if err != nil {
			_ = nc.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		ch, chReqs, err := nc.Accept()
		if err != nil {
			continue
		}
		s.forwards.Add(1)
		go ssh.DiscardRequests(chReqs)
		go func() { _, _ = io.Copy(ch, target); _ = ch.Close() }()
		go func() { _, _ = io.Copy(target, ch); _ = target.Close() }()
	}
}

// keyFile writes an unencrypted OpenSSH private key and returns its path.
func keyFile(t *testing.T) (string, ssh.PublicKey) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	sshPub, _ := ssh.NewPublicKey(pub)
	return path, sshPub
}

func knownHostsFile(t *testing.T, addr string, key ssh.PublicKey) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "known_hosts")
	line := ""
	if key != nil {
		line = knownhosts.Line([]string{knownhosts.Normalize(addr)}, key) + "\n"
	}
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTunnel(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}
	t.Setenv("SSH_AUTH_SOCK", "") // only the key file
	key, pub := keyFile(t)
	srv := startSSH(t, pub)
	host, portStr, _ := net.SplitHostPort(srv.addr)
	port, _ := strconv.Atoi(portStr)
	bastion := &config.SSH{Host: host, Port: port, User: "me", Key: key}
	ctx := context.Background()
	noPrompt := func(string) (string, error) { return "", errors.New("no terminal") }

	t.Run("connects through the bastion", func(t *testing.T) {
		known := knownHostsFile(t, srv.addr, srv.hostKey)
		conn, err := openVia(ctx, Target{URL: dsn, SSH: bastion}, noPrompt, known)
		if err != nil {
			t.Fatal(err)
		}
		res, err := conn.Query(ctx, "select 1", 0)
		if err != nil || string(res.Rows[0][0]) != "1" {
			t.Fatalf("query through the tunnel: %v", err)
		}
		if srv.forwards.Load() == 0 {
			t.Error("the session did not go through the tunnel")
		}
		if err := conn.Close(ctx); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	t.Run("a host name only the bastion resolves", func(t *testing.T) {
		u, err := url.Parse(dsn)
		if err != nil || u.Scheme == "" {
			t.Skip("PGTERM_DSN is not a URL")
		}
		u.Host = "localhost:" + u.Port() // resolved by the bastion, not here
		known := knownHostsFile(t, srv.addr, srv.hostKey)
		conn, err := openVia(ctx, Target{URL: u.String(), SSH: bastion}, noPrompt, known)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close(ctx)
	})
	t.Run("an unknown host key is refused", func(t *testing.T) {
		known := knownHostsFile(t, srv.addr, nil)
		_, err := openVia(ctx, Target{URL: dsn, SSH: bastion}, noPrompt, known)
		if err == nil || !strings.Contains(err.Error(), "not in known_hosts") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a changed host key is refused", func(t *testing.T) {
		_, other, _ := ed25519.GenerateKey(rand.Reader)
		otherPub, _ := ssh.NewPublicKey(other.Public())
		known := knownHostsFile(t, srv.addr, otherPub)
		_, err := openVia(ctx, Target{URL: dsn, SSH: bastion}, noPrompt, known)
		if err == nil || !strings.Contains(err.Error(), "CHANGED") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a key with a passphrase asks for ssh-add", func(t *testing.T) {
		_, priv, _ := ed25519.GenerateKey(rand.Reader)
		block, _ := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("pw"))
		path := filepath.Join(t.TempDir(), "locked")
		_ = os.WriteFile(path, pem.EncodeToMemory(block), 0o600)
		_, err := readKey(path)
		if err == nil || !strings.Contains(err.Error(), "ssh-add") {
			t.Fatalf("err = %v", err)
		}
	})
}
