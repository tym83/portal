package intake_test

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/projection"
)

// TestContract feeds the portal a delivery that the CRM's own program made
// of names and addresses with line breaks, control characters, broken
// letters and thousands of signs. The file lies in the CRM's module, at the
// commit go.mod names, where a test compares it with what the program makes.
func TestContract(t *testing.T) {
	dir, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/aenix-io/aemarket").Output()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "internal", "portal", "testdata", "delivery.json"))
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Put []struct {
			Kind   projection.Kind
			Key    string
			Record json.RawMessage
		}
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	seen := map[projection.Kind]int{}
	for _, x := range d.Put {
		seen[x.Kind]++
		if x.Kind == projection.Organization {
			_, err = projection.ParseOrganization(x.Record)
		} else {
			_, err = projection.ParseMember(x.Record)
		}
		if err != nil {
			t.Errorf("%s %s: %v\n%s", x.Kind, x.Key, err, x.Record)
		}
	}
	if seen[projection.Organization] < 50 || seen[projection.Member] < 50 {
		t.Fatalf("the delivery has only %v", seen)
	}
	crm := keys.New(face.Client, projection.CRM)
	h := serve(t, face.Client, fstest.MapFS{"crm.current": file(crm)})
	if code, body := post(t, h, "/internal/v1/reconciliations", crm, string(raw)); code != http.StatusOK || !strings.Contains(body, `"mark":"contract"`) || !strings.Contains(body, `"refused":[]`) {
		t.Errorf("the delivery: %d %.500s", code, body)
	}
}

// TestRefusalsOverHTTP: the answer to a delivery names the record that was
// left out, and the others are there.
func TestRefusalsOverHTTP(t *testing.T) {
	crm := keys.New(face.Client, projection.CRM)
	h := serve(t, face.Client, fstest.MapFS{"crm.current": file(crm)})
	in := first(t, func(d object) {
		bad := `{"name":"Boris\nB","email":"boris@acme.example","role":"member","expires_at":"2027-03-01T10:00:00Z","state":"invited"}`
		d["put"] = append(d["put"].([]any), object{"kind": "member", "key": "m2", "organization": "acme", "version": 1, "hash": projection.Hash([]byte(bad)), "record": json.RawMessage(bad)})
		var m projection.Digest
		for _, x := range d["put"].([]any)[1:] {
			r := x.(object)
			m.Add(r["key"].(string), 1, r["hash"].(string))
		}
		d["expect"].(object)["member"] = m.Sum()
	})
	code, body := post(t, h, "/internal/v1/reconciliations", crm, in)
	if code != http.StatusOK || !strings.Contains(body, `"refused":[{"kind":"member","key":"m2","reason":"member: name must be one line of at most 300 characters"}]`) || strings.Contains(body, "boris@") {
		t.Errorf("the delivery: %d %s", code, body)
	}
	if code, body := get(t, h, "/internal/v1/members", "Bearer "+crm); code != http.StatusOK || !strings.Contains(body, `"m1"`) || strings.Contains(body, `"m2"`) {
		t.Errorf("the members: %d %s", code, body)
	}
}
