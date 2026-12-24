package projection

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/pkg/platform/mail"
)

// OrganizationRecord is what a guest may know of their own organization and
// of the employee who answers for it. projections.yaml lists the fields.
type OrganizationRecord struct {
	Name         string `json:"name"`
	Phase        string `json:"phase"`
	Language     string `json:"language"`
	ContactName  string `json:"contact_name"`
	ContactTitle string `json:"contact_title"`
	ContactEmail string `json:"contact_email"`
}

// MemberRecord lets one guest in.
type MemberRecord struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	ExpiresAt string `json:"expires_at"`
	State     string `json:"state"`
}

// The states of a member.
const (
	Invited = "invited"
	Active  = "active"
)

// maxText is the longest name or title, in characters.
const maxText = 300

var (
	phases    = []string{"sale", "project", "partner"}
	languages = []string{"en", "ru"}
	roles     = []string{"member"}
	states    = []string{Invited, Active}
)

// ParseOrganization reads an organization strictly.
func ParseOrganization(raw []byte) (OrganizationRecord, error) {
	r, err := strict[OrganizationRecord](raw)
	if err != nil {
		return r, err
	}
	return r, errors.Join(
		line("name", r.Name), line("contact_name", r.ContactName), line("contact_title", r.ContactTitle),
		filled("name", r.Name), oneOf("phase", r.Phase, phases), oneOf("language", r.Language, languages),
		contact("contact_email", r.ContactEmail),
	)
}

// ParseMember reads a member strictly. The address must already be in the
// form sign-in compares with.
func ParseMember(raw []byte) (MemberRecord, error) {
	r, err := strict[MemberRecord](raw)
	if err != nil {
		return r, err
	}
	_, terr := r.Expires()
	return r, errors.Join(
		line("name", r.Name), oneOf("role", r.Role, roles), oneOf("state", r.State, states),
		address("email", r.Email), terr,
	)
}

// Expires is the end of the access.
func (r MemberRecord) Expires() (time.Time, error) {
	t, err := time.Parse(time.RFC3339, r.ExpiresAt)
	if err != nil {
		return time.Time{}, errors.New("expires_at is not a time")
	}
	return t, nil
}

func strict[T any](raw []byte) (T, error) {
	var r T
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, fmt.Errorf("the record does not read: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return r, errors.New("the record has something after its end")
	}
	return r, nil
}

func line(field, s string) error {
	if utf8.RuneCountInString(s) > maxText || strings.ContainsFunc(s, unicode.IsControl) {
		return fmt.Errorf("%s must be one line of at most %d characters", field, maxText)
	}
	return nil
}

func filled(field, s string) error {
	if s == "" {
		return fmt.Errorf("%s is empty", field)
	}
	return nil
}

func oneOf(field, s string, known []string) error {
	if !slices.Contains(known, s) {
		return fmt.Errorf("%s must be one of %s", field, strings.Join(known, ", "))
	}
	return nil
}

func address(field, s string) error {
	if a, ok := mail.Normalize(s); !ok || a != s {
		return fmt.Errorf("%s is not a mail address in lower case", field)
	}
	return nil
}

// contact is an address people read, or none.
func contact(field, s string) error {
	if s == "" {
		return nil
	}
	return address(field, strings.ToLower(s))
}

// Hash is the fingerprint of a record's bytes.
func Hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Digest sums up a whole set of records of one kind, so that both sides can
// tell that nothing is missing and nothing is left over: the lines "key,
// version, hash" in the order of the keys.
type Digest struct{ lines strings.Builder }

// Add takes the next record; the caller goes by key.
func (d *Digest) Add(key string, version int64, hash string) {
	_, _ = fmt.Fprintf(&d.lines, "%s\t%d\t%s\n", key, version, hash)
}

// Sum is the digest of what was added.
func (d *Digest) Sum() string { return Hash([]byte(d.lines.String())) }
