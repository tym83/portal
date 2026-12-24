package projection_test

import (
	"slices"
	"testing"

	"github.com/tym83/portal/internal/face"
	"github.com/tym83/portal/internal/projection"
)

func TestKinds(t *testing.T) {
	for _, c := range []struct {
		app  projection.App
		face face.Face
		want []projection.Kind
	}{
		{projection.CRM, face.Client, []projection.Kind{"organization", "member", "document", "request", "message"}},
		{projection.CRM, face.Partner, []projection.Kind{"organization", "member", "document", "registration", "price_list"}},
		{projection.Finance, face.Client, []projection.Kind{"invoice"}},
		{projection.Finance, face.Partner, []projection.Kind{}},
	} {
		if got := projection.Kinds(c.app, c.face); !slices.Equal(got, c.want) {
			t.Errorf("Kinds(%s, %s) = %v, want %v", c.app, c.face, got, c.want)
		}
	}
	if projection.Allowed(projection.CRM, face.Client, "deal") {
		t.Error("an unknown kind is allowed")
	}
}

func TestParseApp(t *testing.T) {
	if a, err := projection.ParseApp("finance"); err != nil || a != projection.Finance {
		t.Errorf("ParseApp(finance) = %q, %v", a, err)
	}
	if _, err := projection.ParseApp("mail"); err == nil {
		t.Error("an unknown application passed")
	}
}
