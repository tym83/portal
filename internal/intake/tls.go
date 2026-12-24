package intake

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Certificate is the internal listener's certificate: tls.crt and tls.key of
// a directory. It is read again when the files change, so a renewed
// certificate needs no restart.
type Certificate struct {
	cert, key string
	log       *slog.Logger

	mu     sync.Mutex
	loaded *tls.Certificate
	seen   time.Time
}

// OpenCertificate reads the certificate once to refuse a wrong
// installation at the start.
func OpenCertificate(dir string, log *slog.Logger) (*Certificate, error) {
	c := &Certificate{cert: filepath.Join(dir, "tls.crt"), key: filepath.Join(dir, "tls.key"), log: log}
	if err := c.reload(); err != nil {
		return nil, err
	}
	return c, nil
}

// Config is the TLS settings of the listener.
func (c *Certificate) Config() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: c.get}
}

func (c *Certificate) get(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.reload(); err != nil {
		// The files may be caught halfway through a replacement; the
		// certificate read before still works.
		c.log.ErrorContext(hello.Context(), "the certificate was not read again", "error", err)
	}
	return c.loaded, nil
}

func (c *Certificate) reload() error {
	st, err := os.Stat(c.cert)
	if err != nil {
		return fmt.Errorf("certificate: %w", err)
	}
	if c.loaded != nil && st.ModTime().Equal(c.seen) {
		return nil
	}
	pair, err := tls.LoadX509KeyPair(c.cert, c.key)
	if err != nil {
		return fmt.Errorf("certificate: %w", err)
	}
	c.loaded, c.seen = &pair, st.ModTime()
	return nil
}
