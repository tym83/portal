package intake_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/keys"
	"github.com/tym83/portal/internal/projection"
)

func post(t *testing.T, h http.Handler, path, key, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, strings.TrimSpace(w.Body.String())
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type object = map[string]any

// first is the delivery of one organization with one guest.
func first(t *testing.T, change func(object)) string {
	t.Helper()
	organization := `{"name":"Acme","phase":"sale","language":"en","contact_name":"","contact_title":"","contact_email":""}`
	guest := `{"name":"Anna","email":"anna@acme.example","role":"member","expires_at":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `","state":"invited"}`
	var o, m projection.Digest
	o.Add("acme", 0, projection.Hash([]byte(organization)))
	m.Add("m1", 1, projection.Hash([]byte(guest)))
	d := object{
		"base": "", "mark": "a", "revision": 1, "remove": []any{},
		"put": []any{
			object{"kind": "organization", "key": "acme", "organization": "acme", "version": 0, "hash": projection.Hash([]byte(organization)), "record": json.RawMessage(organization)},
			object{"kind": "member", "key": "m1", "organization": "acme", "version": 1, "hash": projection.Hash([]byte(guest)), "record": json.RawMessage(guest)},
		},
		"expect": object{"organization": o.Sum(), "member": m.Sum()},
	}
	if change != nil {
		change(d)
	}
	return jsonOf(t, d)
}

// TestGuestsOverHTTP goes through the CRM's whole conversation.
func TestGuestsOverHTTP(t *testing.T) {
	crm, finance := keys.New(face.Client, projection.CRM), keys.New(face.Client, projection.Finance)
	h := serve(t, face.Client, fstest.MapFS{"crm.current": file(crm), "finance.current": file(finance)})
	const reconciliations, members, revocations = "/internal/v1/reconciliations", "/internal/v1/members", "/internal/v1/revocations"
	expect := func(what string, code int, body string, wantCode int, want string) {
		t.Helper()
		if code != wantCode || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s, want %d with %s", what, code, body, wantCode, want)
		}
	}
	// Finance's key has nothing to do with the guests.
	for _, path := range []string{reconciliations, members, revocations, "/internal/v1/projections/member/m1"} {
		code, body := get(t, h, path, "Bearer "+finance)
		expect("finance reads "+path, code, body, http.StatusForbidden, "kindNotAllowed")
	}
	for path, in := range map[string]string{reconciliations: first(t, nil), revocations: `{"membership":"m1","version":1}`} {
		code, body := post(t, h, path, finance, in)
		expect("finance writes "+path, code, body, http.StatusForbidden, "kindNotAllowed")
		code, body = post(t, h, path, "", in)
		expect("nobody writes "+path, code, body, http.StatusUnauthorized, "badKey")
	}
	code, body := get(t, h, reconciliations, "Bearer "+crm)
	expect("before the first delivery", code, body, http.StatusOK, `{"mark":"","revision":0,"completed_at":""}`)

	code, body = post(t, h, reconciliations, crm, first(t, func(d object) { d["probability"] = 90 }))
	expect("an unknown field of the delivery", code, body, http.StatusBadRequest, "badJSON")
	code, body = post(t, h, reconciliations, crm, first(t, func(d object) {
		d["put"] = append(d["put"].([]any), object{"kind": "invoice", "key": "i", "organization": "acme", "version": 0, "hash": "", "record": object{}})
	}))
	expect("finance's kind with the CRM's key", code, body, http.StatusForbidden, "kindNotAllowed")
	code, body = post(t, h, reconciliations, crm, first(t, func(d object) { d["base"] = "b" }))
	expect("another base", code, body, http.StatusConflict, "otherBase")
	code, body = post(t, h, reconciliations, crm, first(t, func(d object) { d["expect"] = object{} }))
	expect("nothing expected", code, body, http.StatusConflict, "incomplete")
	code, body = post(t, h, reconciliations, crm, first(t, nil))
	expect("the delivery", code, body, http.StatusOK, `"mark":"a"`)

	code, body = get(t, h, members, "Bearer "+crm)
	expect("the members", code, body, http.StatusOK, `"key":"m1"`)
	if strings.Contains(body, "anna@") {
		t.Errorf("the list has an address: %s", body)
	}
	code, body = get(t, h, "/internal/v1/projections/member/m1", "Bearer "+crm)
	expect("one member", code, body, http.StatusOK, `"email":"anna@acme.example"`)

	code, body = post(t, h, revocations, crm, `{"membership":"m1","version":0}`)
	expect("a revocation without a version", code, body, http.StatusUnprocessableEntity, "badRecord")
	code, body = post(t, h, revocations, crm, `{"membership":"m1","version":2}`)
	expect("the closing", code, body, http.StatusOK, `"m1"`)
	code, body = get(t, h, revocations, "Bearer "+crm)
	expect("what is closed", code, body, http.StatusOK, `[{"membership":"m1","version":2}]`)
	code, body = get(t, h, "/internal/v1/projections/member/m1", "Bearer "+crm)
	expect("a closed member", code, body, http.StatusNotFound, "notFound")
	code, body = post(t, h, reconciliations, crm, first(t, func(d object) { d["base"] = "a" }))
	expect("opening what is closed", code, body, http.StatusConflict, "revoked")
}
