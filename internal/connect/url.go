package connect

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Parts are a postgres:// URL taken apart for the connection form. Params
// keeps the query (sslmode and other libpq options) as it was.
type Parts struct {
	Host, Port, User, Password, Database string
	Params                               url.Values
}

// IsURL reports whether s is a postgres:// or postgresql:// URL.
func IsURL(s string) bool {
	return strings.HasPrefix(s, "postgres://") || strings.HasPrefix(s, "postgresql://")
}

// SplitURL takes a postgres:// URL apart. A password in it is returned in
// Parts.Password, so it can go to the keyring rather than config.toml.
func SplitURL(s string) (Parts, error) {
	if !IsURL(s) {
		return Parts{}, errors.New("not a postgres:// URL")
	}
	u, err := url.Parse(s)
	if err != nil {
		return Parts{}, fmt.Errorf("parse url: %w", err)
	}
	p := Parts{
		Host:     u.Hostname(),
		Port:     u.Port(),
		User:     u.User.Username(),
		Database: strings.TrimPrefix(u.Path, "/"),
		Params:   u.Query(),
	}
	p.Password, _ = u.User.Password()
	return p, nil
}

// URL joins the parts into a postgres:// URL without the password.
func (p Parts) URL() string {
	host := p.Host
	if p.Port != "" {
		host = net.JoinHostPort(p.Host, p.Port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]" // IPv6
	}
	u := url.URL{Scheme: "postgres", Host: host, RawQuery: p.Params.Encode()}
	if p.User != "" {
		u.User = url.User(p.User)
	}
	if p.Database != "" {
		u.Path = "/" + p.Database
	}
	return u.String()
}
