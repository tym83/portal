// Command demo shows the screens of a portal with an invented organization
// and a guest who is signed in, for the site check, which cannot sign in
// itself:
//
//	go run ./hack/demo --face=client --listen=127.0.0.1:4173
//
// It fills a store as the CRM does and serves it with the portal's own
// handlers. The pages under /w/ get the guest's cookie on the way in; every
// other page is seen as by a stranger. The program itself has no such door.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/brand"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/letters"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/public"
	"github.com/tym83/portal/internal/store"
	"github.com/tym83/portal/web"
)

const (
	key   = "demo"
	guest = "anna@northwind.example"
)

func main() {
	side := flag.String("face", "client", "client or partner")
	listen := flag.String("listen", "127.0.0.1:4173", "address to serve")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *side, *listen)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, side, listen string) (err error) {
	f, err := face.Parse(side)
	if err != nil {
		return fmt.Errorf("--face: %w", err)
	}
	dir, err := os.MkdirTemp("", "portal-demo-")
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	s, err := store.Open(ctx, dir, f)
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	if err := fill(ctx, s); err != nil {
		return err
	}
	secret, err := signIn(ctx, s)
	if err != nil {
		return err
	}
	ui, err := web.UI(f)
	if err != nil {
		return fmt.Errorf("interface: %w", err)
	}
	pages, err := public.New(public.Config{
		Face: f, Origin: "http://" + listen, Brand: brand.Default(), UI: ui, Ping: s.Ping, Guests: s, Letters: nowhere{},
		Log: slog.New(slog.NewTextHandler(os.Stderr, nil)),
	})
	if err != nil {
		return fmt.Errorf("pages: %w", err)
	}
	server := &http.Server{Addr: listen, Handler: signedIn(pages, f.SessionCookie(secret)), ReadHeaderTimeout: 10 * time.Second}
	ended := make(chan error, 1)
	go func() { ended <- server.ListenAndServe() }()
	// The portal lets nobody in without a fresh list of guests.
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case err := <-ended:
			return fmt.Errorf("serve: %w", err)
		case <-ctx.Done():
			if err := server.Close(); err != nil {
				return fmt.Errorf("stop: %w", err)
			}
			return nil
		case <-tick.C:
			if err := fill(ctx, s); err != nil {
				return errors.Join(err, server.Close())
			}
		}
	}
}

// nowhere is a mail server that sends nothing.
type nowhere struct{}

func (nowhere) SendCode(letters.Code) {}

// fill delivers one organization with one guest; repeating it is a
// reconciliation that finds nothing to change.
func fill(ctx context.Context, s *store.Store) error {
	organization, err := json.Marshal(projection.OrganizationRecord{
		Name: "Northwind Traders", Phase: "sale", Language: "en", ContactName: "Vera Sales", ContactTitle: "Account manager", ContactEmail: "vera@seller.example",
	})
	if err != nil {
		return fmt.Errorf("organization: %w", err)
	}
	member, err := json.Marshal(projection.MemberRecord{
		Name: "Anna", Email: guest, Role: "member", ExpiresAt: "2099-01-01T00:00:00Z", State: projection.Active,
	})
	if err != nil {
		return fmt.Errorf("member: %w", err)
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
	at, err := s.Standing(ctx)
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	refused, err := s.Reconcile(ctx, projection.CRM, store.Delivery{Base: at.Mark, Mark: "demo", Revision: 1, Put: put, Expect: expect})
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if len(refused) > 0 {
		return fmt.Errorf("data: %+v", refused)
	}
	return nil
}

func signIn(ctx context.Context, s *store.Store) (string, error) {
	b := store.Browser{Secret: store.NewSecret(), Network: "127.0.0.1"}
	code, err := s.NewCode(ctx, b, guest)
	if err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	secret, err := s.SignIn(ctx, b, code, "")
	if err != nil {
		return "", fmt.Errorf("sign-in: %w", err)
	}
	return secret, nil
}

// signedIn adds the cookie to the pages of the organization and to what
// they ask for.
func signedIn(next http.Handler, cookie *http.Cookie) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, err := url.Parse(r.Referer())
		if strings.HasPrefix(r.URL.Path, "/w/") || (err == nil && strings.HasPrefix(from.Path, "/w/")) {
			r.AddCookie(cookie)
		}
		next.ServeHTTP(w, r)
	})
}
