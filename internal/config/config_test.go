package config_test

import (
	"io"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/tym83/portal/internal/config"
	"github.com/tym83/portal/internal/face"
)

func read(args []string, env map[string]string) (config.Config, error) {
	return config.Read(args, func(k string) string { return env[k] }, io.Discard)
}

func TestRead(t *testing.T) {
	c, err := read([]string{"--face=partner"}, map[string]string{
		"PORTAL_DATA_DIR": "/data", "PORTAL_PUBLIC_URL": "https://partners.example.com/", "PORTAL_LISTEN": ":8080",
		"PORTAL_INTERNAL_LISTEN": ":8443", "PORTAL_KEYS_DIR": "/keys", "PORTAL_TLS_DIR": "/tls", "PORTAL_BRAND_FILE": "/brand/brand.yaml",
	})
	want := config.Config{
		Face: face.Partner, Origin: "https://partners.example.com", Listen: ":8080", InternalListen: ":8443",
		DataDir: "/data", BrandFile: "/brand/brand.yaml", KeysDir: "/keys", TLSDir: "/tls",
	}
	if err != nil || !reflect.DeepEqual(c, want) || !c.HTTPS() {
		t.Fatalf("got %+v, %v", c, err)
	}
	c, err = read([]string{"--face", "client"}, map[string]string{"PORTAL_DATA_DIR": "data"})
	if err != nil || c.Origin != "http://127.0.0.1:8080" || c.InternalListen != "" || c.HTTPS() {
		t.Fatalf("a trial on one's own machine: %+v, %v", c, err)
	}
}

func TestRefusals(t *testing.T) {
	good := map[string]string{"PORTAL_DATA_DIR": "/data", "PORTAL_PUBLIC_URL": "https://clients.example.com"}
	for _, c := range []struct {
		name  string
		args  []string
		key   string
		value string
		want  string
	}{
		{"no face", nil, "", "", "--face"},
		{"both faces", []string{"--face=client,partner"}, "", "", "--face"},
		{"an extra argument", []string{"--face=client", "serve"}, "", "", "serve"},
		{"no data directory", []string{"--face=client"}, "PORTAL_DATA_DIR", "", "PORTAL_DATA_DIR"},
		{"plain HTTP", []string{"--face=client"}, "PORTAL_PUBLIC_URL", "http://clients.example.com", "https://"},
		{"a path in the address", []string{"--face=client"}, "PORTAL_PUBLIC_URL", "https://example.com/clients", "a scheme and a host"},
		{"an internal listener without keys", []string{"--face=client"}, "PORTAL_INTERNAL_LISTEN", ":8443", "PORTAL_KEYS_DIR"},
	} {
		t.Run(c.name, func(t *testing.T) {
			env := maps.Clone(good)
			env[c.key] = c.value
			_, err := read(c.args, env)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}

func TestMailAndProxies(t *testing.T) {
	good := map[string]string{
		"PORTAL_DATA_DIR": "/data", "PORTAL_PUBLIC_URL": "https://clients.example.com",
		"PORTAL_SMTP_HOST": "mail.example.com", "PORTAL_SMTP_USER": "u", "PORTAL_SMTP_PASSWORD": "p", "PORTAL_MAIL_FROM": "Portal@example.com",
		"PORTAL_TRUSTED_PROXIES": "10.1.2.3/8, fd00::/8",
	}
	c, err := read([]string{"--face=client"}, good)
	if err != nil || c.Mail.Addr() != "mail.example.com:587" || c.Mail.HeloName != "clients.example.com" || c.MailFrom != "portal@example.com" {
		t.Fatalf("mail %+v from %q, %v", c.Mail, c.MailFrom, err)
	}
	if len(c.Proxies) != 2 || c.Proxies[0].String() != "10.0.0.0/8" {
		t.Errorf("proxies %v", c.Proxies)
	}
	for key, value := range map[string]string{
		"PORTAL_MAIL_FROM": "", "PORTAL_SMTP_PORT": "x", "PORTAL_SMTP_PASSWORD": "", "PORTAL_TRUSTED_PROXIES": "10.0.0.1",
	} {
		env := maps.Clone(good)
		env[key] = value
		if _, err := read([]string{"--face=client"}, env); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s=%q: %v", key, value, err)
		}
	}
}
