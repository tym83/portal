// Package config reads the settings of a portal process: the face from the
// command line, the rest from the environment.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"

	"github.com/tym83/portal/internal/face"
)

// Config is the settings of one process.
type Config struct {
	Face face.Face
	// Origin is the portal's own address as browsers send it in the header
	// Origin: a scheme and a host.
	Origin string
	// Listen is where guests are served, InternalListen where the owner
	// applications are; without the latter there is no internal listener.
	Listen, InternalListen string
	DataDir                string
	// BrandFile is the installation's brand; empty for the neutral one.
	BrandFile string
	// KeysDir holds the keys of the owner applications, TLSDir the internal
	// listener's certificate (tls.crt, tls.key).
	KeysDir, TLSDir string
}

// HTTPS reports whether browsers reach the portal over HTTPS.
func (c Config) HTTPS() bool {
	u, err := url.Parse(c.Origin)
	return err == nil && u.Scheme == "https"
}

// Read reads the settings. Usage goes to out.
func Read(args []string, env func(string) string, out io.Writer) (Config, error) {
	flags := flag.NewFlagSet("portal", flag.ContinueOnError)
	flags.SetOutput(out)
	side := flags.String("face", "", "the side this process shows: client or partner")
	if err := flags.Parse(args); err != nil {
		return Config{}, fmt.Errorf("arguments: %w", err)
	}
	if flags.NArg() > 0 {
		return Config{}, fmt.Errorf("unknown argument %q", flags.Arg(0))
	}
	f, err := face.Parse(*side)
	if err != nil {
		return Config{}, fmt.Errorf("--face: %w", err)
	}
	or := func(name, fallback string) string {
		if v := env(name); v != "" {
			return v
		}
		return fallback
	}
	c := Config{
		Face:           f,
		Listen:         or("PORTAL_LISTEN", "127.0.0.1:8080"),
		InternalListen: env("PORTAL_INTERNAL_LISTEN"),
		DataDir:        env("PORTAL_DATA_DIR"),
		BrandFile:      env("PORTAL_BRAND_FILE"),
		KeysDir:        env("PORTAL_KEYS_DIR"),
		TLSDir:         env("PORTAL_TLS_DIR"),
	}
	if c.DataDir == "" {
		return Config{}, errors.New("PORTAL_DATA_DIR is not set: name the directory for the portal's data")
	}
	if c.Origin, err = origin(or("PORTAL_PUBLIC_URL", "http://"+c.Listen)); err != nil {
		return Config{}, fmt.Errorf("PORTAL_PUBLIC_URL: %w", err)
	}
	if c.InternalListen != "" && (c.KeysDir == "" || c.TLSDir == "") {
		return Config{}, errors.New("PORTAL_INTERNAL_LISTEN needs PORTAL_KEYS_DIR and PORTAL_TLS_DIR: the internal listener works only with keys and over TLS")
	}
	return c, nil
}

// origin checks the portal's address. Plain HTTP is for a trial on one's
// own machine: elsewhere a browser would refuse the session cookie.
func origin(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("it is not an address")
	}
	if u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return "", fmt.Errorf("%q must be a scheme and a host, such as https://clients.example.com", s)
	}
	if u.Scheme == "https" || (u.Scheme == "http" && loopback(u.Hostname())) {
		return u.Scheme + "://" + u.Host, nil
	}
	return "", fmt.Errorf("%q must start with https://", s)
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}
