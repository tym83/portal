// Command portal shows a company's clients or its partners what the company
// has published for them.
//
//	portal --face=client      serve a face
//	portal key --face=client --app=crm      make a key for an owner application
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
	"github.com/aenix-io/aemarket/pkg/platform/mail"

	"github.com/tym83/portal/internal/config"
	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/intake"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/letters"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/public"
	"github.com/tym83/portal/internal/store"
	"github.com/tym83/portal/web"
)

// version is set by the build.
var version = "dev"

const (
	headerTimeout = 10 * time.Second
	readTimeout   = time.Minute
	idleTimeout   = 2 * time.Minute
	maxHeaders    = 32 << 10
	stopTimeout   = 15 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "portal:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, env func(string) string, out, errs io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "version":
			return printLine(out, version)
		case "key":
			return makeKey(args[1:], out, errs)
		}
	}
	c, err := config.Read(args, env, errs)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	ui, err := web.UI(c.Face)
	if err != nil {
		return fmt.Errorf("interface: %w", err)
	}
	return serve(ctx, c, ui, slog.New(slog.NewJSONHandler(errs, nil)).With("face", string(c.Face)))
}

// makeKey prints a new key; it goes straight into the Secret of the portal
// and into the one of the application.
func makeKey(args []string, out, errs io.Writer) error {
	flags := flag.NewFlagSet("portal key", flag.ContinueOnError)
	flags.SetOutput(errs)
	side := flags.String("face", "", "the face the key opens: client or partner")
	app := flags.String("app", "", "the application that will use it: crm or finance")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("arguments: %w", err)
	}
	f, err := face.Parse(*side)
	if err != nil {
		return fmt.Errorf("--face: %w", err)
	}
	a, err := projection.ParseApp(*app)
	if err != nil {
		return fmt.Errorf("--app: %w", err)
	}
	return printLine(out, keys.New(f, a))
}

func printLine(out io.Writer, s string) error {
	if _, err := fmt.Fprintln(out, s); err != nil {
		return fmt.Errorf("output: %w", err)
	}
	return nil
}

// serve runs the listeners until the context ends or one of them fails.
func serve(ctx context.Context, c config.Config, ui fs.FS, log *slog.Logger) (err error) {
	look, err := brand.Load(c.BrandFile)
	if err != nil {
		return fmt.Errorf("brand file: %w", err)
	}
	data, err := store.Open(ctx, c.DataDir, c.Face)
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	// The work beside the listeners ends before the data is closed.
	ctx, stop := context.WithCancel(ctx)
	var work sync.WaitGroup
	defer func() {
		stop()
		work.Wait()
		err = errors.Join(err, data.Close())
	}()

	settings := public.Config{
		Face: c.Face, Origin: c.Origin, HTTPS: c.HTTPS(), Brand: look, UI: ui, Ping: data.Ping, Guests: data, Proxies: c.Proxies, Log: log,
	}
	if c.Mail.Host == "" {
		log.WarnContext(ctx, "no mail server is set (PORTAL_SMTP_HOST), so nobody can sign in")
	} else {
		office, err := letters.New(letters.Config{Face: c.Face, Origin: c.Origin, From: c.MailFrom, Brand: look, Sender: mail.NewSMTPSender(c.Mail), Data: data, Log: log})
		if err != nil {
			return fmt.Errorf("mail: %w", err)
		}
		settings.Letters = office
		work.Go(func() { office.Run(ctx) })
	}
	work.Go(func() { tidy(ctx, data, log) })
	guests, err := public.New(settings)
	if err != nil {
		return fmt.Errorf("guests' listener: %w", err)
	}
	servers := []*http.Server{newServer(c.Listen, guests, log)}
	if c.InternalListen != "" {
		ring, err := keys.Open(c.Face, os.DirFS(c.KeysDir))
		if err != nil {
			return fmt.Errorf("PORTAL_KEYS_DIR: %w", err)
		}
		cert, err := intake.OpenCertificate(c.TLSDir, log)
		if err != nil {
			return fmt.Errorf("PORTAL_TLS_DIR: %w", err)
		}
		internal := newServer(c.InternalListen, intake.New(c.Face, ring, data, log), log)
		internal.TLSConfig = cert.Config()
		servers = append(servers, internal)
	}
	log.InfoContext(ctx, "starting", "version", version, "address", c.Origin, "format", data.Format())
	return listen(ctx, servers)
}

// tidyEvery is how often what ran out is removed.
const tidyEvery = time.Minute

func tidy(ctx context.Context, data *store.Store, log *slog.Logger) {
	tick := time.NewTicker(tidyEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := data.Tidy(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "what ran out was not removed", "error", err)
			}
		}
	}
}

func newServer(address string, h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr: address, Handler: h, ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		ReadHeaderTimeout: headerTimeout, ReadTimeout: readTimeout, WriteTimeout: readTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaders,
	}
}

func listen(ctx context.Context, servers []*http.Server) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ended := make(chan error, len(servers))
	for _, s := range servers {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", s.Addr)
		if err != nil {
			return fmt.Errorf("listen: %w", err)
		}
		go func() {
			defer stop()
			if s.TLSConfig != nil {
				ended <- s.ServeTLS(l, "", "")
				return
			}
			ended <- s.Serve(l)
		}()
	}
	<-ctx.Done()
	// The requests under way finish; ctx is already done.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	var errs []error
	for _, s := range servers {
		errs = append(errs, s.Shutdown(finish))
	}
	for range servers {
		if err := <-ended; !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
