// Command demo runs a built portal with an invented organization and a
// guest who is signed in, for the site check, which cannot sign in itself:
//
//	go run ./hack/demo --face=client --listen=127.0.0.1:4173 --program=./portal
//
// It writes the data, starts the program on it and puts a proxy in front.
// The proxy adds the guest's cookie to the pages under /w/; every other
// page is seen as by a stranger. The program itself has no such door.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

const (
	key   = "demo"
	guest = "anna@northwind.example"
)

func main() {
	side := flag.String("face", "client", "client or partner")
	listen := flag.String("listen", "127.0.0.1:4173", "address of the proxy")
	program := flag.String("program", "./portal", "the built portal")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *side, *listen, *program)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, side, listen, program string) error {
	f, err := face.Parse(side)
	if err != nil {
		return fmt.Errorf("--face: %w", err)
	}
	dir, err := os.MkdirTemp("", "portal-demo-")
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	secret, err := fill(ctx, dir, f)
	if err != nil {
		return err
	}
	inner, err := free(ctx)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, program, "--face="+side) //nolint:gosec // the caller names the program they built
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	// The address is never dialled unless somebody asks for a code.
	cmd.Env = append(os.Environ(), "PORTAL_DATA_DIR="+dir, "PORTAL_LISTEN="+inner, "PORTAL_PUBLIC_URL=http://"+listen,
		"PORTAL_SMTP_HOST=127.0.0.1", "PORTAL_MAIL_FROM=portal@northwind.example")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the portal: %w", err)
	}
	server := &http.Server{Addr: listen, Handler: proxy(inner, f.SessionCookieName()+"="+secret), ReadHeaderTimeout: 10 * time.Second}
	ended := make(chan error, 1)
	go func() { ended <- server.ListenAndServe() }()
	select {
	case err = <-ended:
	case <-ctx.Done():
		err = server.Close()
	}
	if waited := cmd.Wait(); ctx.Err() == nil {
		err = errors.Join(err, waited)
	}
	return err
}

// fill writes one organization with one guest and signs the guest in.
func fill(ctx context.Context, dir string, f face.Face) (secret string, err error) {
	s, err := store.Open(ctx, dir, f)
	if err != nil {
		return "", fmt.Errorf("data: %w", err)
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	organization, err := json.Marshal(projection.OrganizationRecord{
		Name: "Northwind Traders", Phase: "sale", Language: "en", ContactName: "Vera Sales", ContactTitle: "Account manager", ContactEmail: "vera@seller.example",
	})
	if err != nil {
		return "", fmt.Errorf("organization: %w", err)
	}
	member, err := json.Marshal(projection.MemberRecord{
		Name: "Anna", Email: guest, Role: "member", ExpiresAt: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339), State: projection.Active,
	})
	if err != nil {
		return "", fmt.Errorf("member: %w", err)
	}
	put := []store.Record{
		{Kind: projection.Organization, Key: key, Organization: key, Hash: projection.Hash(organization), Body: organization},
		{Kind: projection.Member, Key: "guest", Organization: key, Version: 1, Hash: projection.Hash(member), Body: member},
	}
	expect := map[projection.Kind]string{}
	for _, r := range put {
		var d projection.Digest
		d.Add(r.Key, r.Version, r.Hash)
		expect[r.Kind] = d.Sum()
	}
	if err := s.Reconcile(ctx, projection.CRM, store.Delivery{Mark: "demo", Revision: 1, Put: put, Expect: expect}); err != nil {
		return "", fmt.Errorf("data: %w", err)
	}
	b := store.Browser{Secret: store.NewSecret(), Network: "127.0.0.1"}
	code, err := s.NewCode(ctx, b, guest)
	if err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	if secret, err = s.SignIn(ctx, b, code, ""); err != nil {
		return "", fmt.Errorf("sign-in: %w", err)
	}
	return secret, nil
}

// free is an address of this machine nobody listens on.
func free(ctx context.Context) (string, error) {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listen: %w", err)
	}
	return l.Addr().String(), l.Close()
}

// proxy adds the cookie to the pages of the organization and to what they
// ask for.
func proxy(inner, cookie string) http.Handler {
	return &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(&url.URL{Scheme: "http", Host: inner})
		from, err := url.Parse(r.In.Referer())
		if strings.HasPrefix(r.In.URL.Path, "/w/") || (err == nil && strings.HasPrefix(from.Path, "/w/")) {
			r.Out.Header.Set("Cookie", cookie)
		}
	}}
}
