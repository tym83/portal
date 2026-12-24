package face_test

import (
	"testing"

	"github.com/tym83/portal/internal/face"
)

func TestParse(t *testing.T) {
	for _, f := range face.All {
		if got, err := face.Parse(string(f)); err != nil || got != f {
			t.Errorf("Parse(%q) = %q, %v", f, got, err)
		}
	}
	for _, s := range []string{"", "Client", "client,partner", "admin"} {
		if _, err := face.Parse(s); err == nil {
			t.Errorf("Parse(%q) passed", s)
		}
	}
}

func TestSessionCookie(t *testing.T) {
	for _, c := range []struct {
		cookie string
		want   string
	}{
		{face.Client.SessionCookie("v").String(), "__Host-client_session=v; Path=/; Max-Age=1209600; HttpOnly; Secure; SameSite=Lax"},
		{face.Partner.SessionCookie("v").String(), "__Host-partner_session=v; Path=/; Max-Age=1209600; HttpOnly; Secure; SameSite=Lax"},
		{face.Client.SessionCookie("").String(), "__Host-client_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax"},
	} {
		if c.cookie != c.want {
			t.Errorf("cookie %q, want %q", c.cookie, c.want)
		}
	}
}
