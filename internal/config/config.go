// Package config reads the settings of a portal process: the face from the
// command line, the rest from the environment.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/mail"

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
	// Mail is the mail server and MailFrom the address letters come from;
	// without a server nobody can sign in.
	Mail     mail.Config
	MailFrom string
	// Proxies are the networks of our own proxies (the ingress).
	Proxies []netip.Prefix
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
	if err := c.readMail(env); err != nil {
		return Config{}, err
	}
	if c.Proxies, err = networks(env("PORTAL_TRUSTED_PROXIES")); err != nil {
		return Config{}, err
	}
	if c.InternalListen != "" && (c.KeysDir == "" || c.TLSDir == "") {
		return Config{}, errors.New("PORTAL_INTERNAL_LISTEN needs PORTAL_KEYS_DIR and PORTAL_TLS_DIR: the internal listener works only with keys and over TLS")
	}
	return c, nil
}

// smtpPrefix starts the variables of the mail server.
const smtpPrefix = "PORTAL_SMTP_"

func (c *Config) readMail(env func(string) string) error {
	m, err := mail.ConfigFromEnv(smtpPrefix, env)
	if errors.Is(err, mail.ErrNotConfigured) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("mail server: %w", err)
	}
	from, ok := mail.Normalize(env("PORTAL_MAIL_FROM"))
	if !ok {
		return errors.New("PORTAL_MAIL_FROM must be the mail address letters come from")
	}
	if u, err := url.Parse(c.Origin); err == nil {
		m.HeloName = u.Hostname()
	}
	c.Mail, c.MailFrom = m, from
	return nil
}

// networks reads a list of networks such as 10.0.0.0/8, separated by
// commas.
func networks(s string) ([]netip.Prefix, error) {
	var list []netip.Prefix
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, fmt.Errorf("PORTAL_TRUSTED_PROXIES: %q is not a network such as 10.0.0.0/8", part)
		}
		list = append(list, p.Masked())
	}
	return list, nil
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
