// Package keys checks the keys with which owner applications call the
// internal listener. Every pair of an application and a face has a key of
// its own, written as <face>.<application>.<secret>, so a key taken from one
// face is refused by the other even when both were given the same files.
package keys

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

const (
	secretBytes = 32
	maxKeyFile  = 512
)

// slots are the keys an application may use: while a key is replaced, the
// portal accepts the current and the next one.
var slots = []string{"current", "next"}

// New makes a key for an application on a face.
func New(f face.Face, a projection.App) string {
	b := make([]byte, secretBytes)
	_, _ = rand.Read(b) // never fails: crypto/rand stops the program instead
	return prefix(f, a) + base64.RawURLEncoding.EncodeToString(b)
}

func prefix(f face.Face, a projection.App) string { return string(f) + "." + string(a) + "." }

// Ring is the keys of one face: the files <application>.current and
// <application>.next of a directory. They are read at every call, so a
// replaced Secret takes effect without a restart.
type Ring struct {
	face face.Face
	dir  fs.FS
}

// Open reads the keys once to refuse a wrong installation at the start.
func Open(f face.Face, dir fs.FS) (*Ring, error) {
	r := &Ring{face: f, dir: dir}
	n := 0
	for _, a := range projection.Apps {
		for _, slot := range slots {
			k, err := r.read(a, slot)
			if err != nil {
				return nil, err
			}
			if k != "" {
				n++
			}
		}
	}
	if n == 0 {
		return nil, errors.New("no key of an owner application: the directory needs crm.current")
	}
	return r, nil
}

// read is the key of a slot; "" when there is none.
func (r *Ring) read(a projection.App, slot string) (string, error) {
	name := string(a) + "." + slot
	raw, err := fs.ReadFile(r.dir, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("key %s: %w", name, err)
	}
	k := strings.TrimSpace(string(raw))
	if k == "" {
		return "", nil
	}
	// The messages never quote the key.
	secret, ok := strings.CutPrefix(k, prefix(r.face, a))
	if !ok {
		return "", fmt.Errorf("key %s does not start with %q: it was made for another face or application", name, prefix(r.face, a))
	}
	if b, err := base64.RawURLEncoding.DecodeString(secret); err != nil || len(b) < secretBytes || len(raw) > maxKeyFile {
		return "", fmt.Errorf("key %s is malformed: make one with the command portal key", name)
	}
	return k, nil
}

// Match finds the application a key belongs to. It compares with every key
// in constant time, so the time of a refusal says nothing about the keys.
// A key file that broke after the start matches nothing and is reported; the
// other keys keep working, since the CRM must always be able to close a
// guest's access.
func (r *Ring) Match(given string) (projection.App, bool, error) {
	got := sha256.Sum256([]byte(given))
	var found projection.App
	var broken error
	for _, a := range projection.Apps {
		for _, slot := range slots {
			k, err := r.read(a, slot)
			broken = errors.Join(broken, err)
			want := sha256.Sum256([]byte(k))
			if subtle.ConstantTimeCompare(got[:], want[:]) == 1 && k != "" {
				found = a
			}
		}
	}
	return found, found != "", broken
}
