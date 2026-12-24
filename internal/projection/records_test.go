package projection

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestFieldLists: the structures have the fields of projections.yaml and no
// other.
func TestFieldLists(t *testing.T) {
	raw, err := os.ReadFile("projections.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := yaml.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for kind, typ := range map[Kind]reflect.Type{Organization: reflect.TypeFor[OrganizationRecord](), Member: reflect.TypeFor[MemberRecord]()} {
		for f := range typ.Fields() {
			got[string(kind)] = append(got[string(kind)], f.Tag.Get("json"))
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the structures have %v, the list %v", got, want)
	}
}

const (
	goodOrganization = `{"name":"Acme","phase":"sale","language":"en","contact_name":"Vera","contact_title":"","contact_email":"Vera@seller.example"}`
	goodMember       = `{"name":"Anna","email":"anna@acme.example","role":"member","expires_at":"2027-03-01T10:00:00Z","state":"invited"}`
)

func TestParse(t *testing.T) {
	organization := func(raw string) error { _, err := ParseOrganization([]byte(raw)); return err }
	member := func(raw string) error { _, err := ParseMember([]byte(raw)); return err }
	for _, c := range []struct {
		name     string
		parse    func(string) error
		good     string
		old, new string
		want     string
	}{
		{"an organization", organization, goodOrganization, "", "", ""},
		{"no contact now", organization, goodOrganization, "Vera@seller.example", "", ""},
		{"a member", member, goodMember, "", "", ""},
		{"an unknown field", organization, goodOrganization, `"name"`, `"probability":90,"name"`, "unknown field"},
		{"an unknown field of a member", member, goodMember, `"name"`, `"crm_id":"x","name"`, "unknown field"},
		{"no name", organization, goodOrganization, "Acme", "", "name is empty"},
		{"another phase", organization, goodOrganization, "sale", "lost", "phase"},
		{"another language", organization, goodOrganization, `"en"`, `"de"`, "language"},
		{"two lines", organization, goodOrganization, "Acme", `Acme\r\nBcc: x`, "one line"},
		{"a long name", organization, goodOrganization, "Acme", strings.Repeat("x", 301), "one line"},
		{"another role", member, goodMember, `"member"`, `"admin"`, "role"},
		{"another state", member, goodMember, "invited", "revoked", "state"},
		{"an address in upper case", member, goodMember, "anna@", "Anna@", "email"},
		{"no address", member, goodMember, "anna@acme.example", "", "email"},
		{"no time", member, goodMember, "2027-03-01T10:00:00Z", "soon", "expires_at"},
		{"something after it", member, goodMember, `"invited"}`, `"invited"}{}`, "after its end"},
	} {
		err := c.parse(strings.Replace(c.good, c.old, c.new, 1))
		if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
