// Package storetest fills a store the way the CRM does, for the tests of
// the packages above it. No data here is of a real person or company.
package storetest

import (
	"cmp"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
	"github.com/tym83/portal/internal/store"
)

// The people and the organizations of the tests.
const (
	Acme       = "acme-key"
	Bridgewell = "bridgewell-key"
	Anna       = "anna@acme.example"
	Boris      = "boris@bridgewell.example"
	// AnnasMembership is the id of Anna's access, BorissMembership of
	// Boris's.
	AnnasMembership  = "m-anna"
	BorissMembership = "m-boris"
)

// Open is an empty store of a face, in which nobody may enter yet.
func Open(tb testing.TB, f face.Face) *store.Store {
	tb.Helper()
	s, err := store.Open(tb.Context(), tb.TempDir(), f)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = s.Close() })
	return s
}

// TwoGuests is a store with two organizations and a guest in each.
func TwoGuests(tb testing.TB, f face.Face) *store.Store {
	tb.Helper()
	s := Open(tb, f)
	Deliver(tb, s, "", "first", Organization(tb, Acme, "Acme"), Organization(tb, Bridgewell, "Bridgewell"),
		Member(tb, AnnasMembership, Acme, "Anna", Anna), Member(tb, BorissMembership, Bridgewell, "Boris", Boris))
	return s
}

// Organization is an organization with a contact.
func Organization(tb testing.TB, key, name string) store.Record {
	tb.Helper()
	return record(tb, projection.Organization, key, key, 0, projection.OrganizationRecord{
		Name: name, Phase: "sale", Language: "en", ContactName: "Vera Sales", ContactTitle: "Account manager", ContactEmail: "vera@seller.example",
	})
}

// Member is an invited guest with a day of access.
func Member(tb testing.TB, id, organization, name, email string) store.Record {
	tb.Helper()
	return record(tb, projection.Member, id, organization, 1, projection.MemberRecord{
		Name: name, Email: email, Role: "member", ExpiresAt: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339), State: projection.Invited,
	})
}

func record(tb testing.TB, k projection.Kind, key, organization string, version int64, body any) store.Record {
	tb.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		tb.Fatal(err)
	}
	return store.Record{Kind: k, Key: key, Organization: organization, Version: version, Hash: projection.Hash(raw), Body: raw}
}

// Deliver writes the records as one reconciliation. They must be all there
// is afterwards.
func Deliver(tb testing.TB, s *store.Store, base, mark string, records ...store.Record) {
	tb.Helper()
	d := store.Delivery{Base: base, Mark: mark, Revision: 1, Put: records, Expect: Digests(records)}
	if refused, err := s.Reconcile(tb.Context(), projection.CRM, d); err != nil || len(refused) != 0 {
		tb.Fatal(err)
	}
}

// Digests are what a delivery of the records expects.
func Digests(records []store.Record) map[projection.Kind]string {
	sorted := slices.SortedFunc(slices.Values(records), func(a, b store.Record) int { return cmp.Compare(a.Key, b.Key) })
	organizations, members := projection.Digest{}, projection.Digest{}
	for _, r := range sorted {
		if r.Kind == projection.Member {
			members.Add(r.Key, r.Version, r.Hash)
		} else {
			organizations.Add(r.Key, r.Version, r.Hash)
		}
	}
	return map[projection.Kind]string{projection.Organization: organizations.Sum(), projection.Member: members.Sum()}
}
