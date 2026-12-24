// Package projection names the copies of records that owner applications
// publish to a portal: which application writes a kind, and on which face
// guests see it.
package projection

import (
	"fmt"
	"slices"

	"github.com/tym83/portal/internal/face"
)

// App is an owner application, the program that holds the original records.
type App string

// The owner applications.
const (
	CRM     App = "crm"
	Finance App = "finance"
)

// Apps lists the owner applications.
var Apps = []App{CRM, Finance}

// ParseApp reads an application's name.
func ParseApp(s string) (App, error) {
	if a := App(s); slices.Contains(Apps, a) {
		return a, nil
	}
	return "", fmt.Errorf("the application is %q, it must be crm or finance", s)
}

// Kind is a kind of projection.
type Kind string

// The kinds of the first slices.
const (
	Organization Kind = "organization"
	Member       Kind = "member"
	Document     Kind = "document"
	Request      Kind = "request"
	Message      Kind = "message"
	Registration Kind = "registration"
	PriceList    Kind = "price_list"
	Invoice      Kind = "invoice"
)

type rule struct {
	kind  Kind
	owner App
	faces []face.Face
}

var rules = []rule{
	{Organization, CRM, face.All},
	{Member, CRM, face.All},
	{Document, CRM, face.All},
	{Request, CRM, []face.Face{face.Client}},
	{Message, CRM, []face.Face{face.Client}},
	{Registration, CRM, []face.Face{face.Partner}},
	{PriceList, CRM, []face.Face{face.Partner}},
	{Invoice, Finance, []face.Face{face.Client}},
}

// Kinds are the kinds an application may write on a face.
func Kinds(a App, f face.Face) []Kind {
	kinds := []Kind{}
	for _, r := range rules {
		if r.owner == a && slices.Contains(r.faces, f) {
			kinds = append(kinds, r.kind)
		}
	}
	return kinds
}

// Allowed reports whether an application may write a kind on a face.
func Allowed(a App, f face.Face, k Kind) bool { return slices.Contains(Kinds(a, f), k) }
