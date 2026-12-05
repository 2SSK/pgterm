package connect

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/2SSK/pgterm/internal/config"
)

// tunnel opens an SSH connection to the bastion. Keys come from the
// ssh-agent and from s.Key; the host key must already be in knownHosts, as
// pgterm never accepts an unknown key on its own.
func tunnel(s config.SSH, knownHosts string) (*ssh.Client, error) {
	port := s.Port
	if port == 0 {
		port = 22
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(port))

	hostKey, err := knownhosts.New(knownHosts)
	if err != nil {
		return nil, fmt.Errorf("ssh: read %s: %w (connect once with ssh to add %s)", knownHosts, err, s.Host)
	}

	var auth []ssh.AuthMethod
	var closeAgent func() error
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if c, err := net.Dial("unix", sock); err == nil {
			auth = append(auth, ssh.PublicKeysCallback(agent.NewClient(c).Signers))
			closeAgent = c.Close
		}
	}
	if closeAgent != nil {
		defer func() { _ = closeAgent() }()
	}
	if s.Key != "" {
		signer, err := readKey(s.Key)
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if len(auth) == 0 {
		return nil, errors.New("ssh: no ssh-agent and no key: set the key file, or run ssh-agent")
	}

	client, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            s.User,
		Auth:            auth,
		HostKeyCallback: hostKey,
		Timeout:         dialTimeout,
	})
	if err != nil {
		return nil, explainSSH(err, s, port)
	}
	return client, nil
}

func readKey(path string) (ssh.Signer, error) {
	path = expandHome(path)
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ssh key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(pem)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		return nil, fmt.Errorf("ssh key %s has a passphrase: add it to the ssh-agent with ssh-add", path)
	}
	if err != nil {
		return nil, fmt.Errorf("ssh key %s: %w", path, err)
	}
	return signer, nil
}

// explainSSH turns host key failures into what to do about them.
func explainSSH(err error, s config.SSH, port int) error {
	var keyErr *knownhosts.KeyError
	if errors.As(err, &keyErr) {
		if len(keyErr.Want) == 0 {
			return fmt.Errorf("ssh: %s is not in known_hosts: check its key with ssh -p %d %s@%s once, then connect again", s.Host, port, s.User, s.Host)
		}
		return fmt.Errorf("ssh: the host key of %s CHANGED since it was saved in known_hosts: refusing to connect", s.Host)
	}
	return fmt.Errorf("ssh %s@%s:%d: %w", s.User, s.Host, port, err)
}

func expandHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// defaultKnownHosts is ~/.ssh/known_hosts.
func defaultKnownHosts() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "known_hosts")
}
