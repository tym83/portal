// Package face names the two sides of the program. A process shows one of
// them, so a break-in on the clients' side does not open the partners' data.
package face

import (
	"fmt"
	"net/http"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
)

// Face is the side a process shows.
type Face string

// The faces.
const (
	Client  Face = "client"
	Partner Face = "partner"
)

// All lists the faces.
var All = []Face{Client, Partner}

// SessionLife is how long a guest stays signed in, BrowserLife how long a
// browser is remembered.
const (
	SessionLife = 14 * 24 * time.Hour
	BrowserLife = 365 * 24 * time.Hour
)

// Parse reads a face's name.
func Parse(s string) (Face, error) {
	for _, f := range All {
		if s == string(f) {
			return f, nil
		}
	}
	return "", fmt.Errorf("the face is %q, it must be client or partner", s)
}

// App is the name the installation's brand file knows the face by.
func (f Face) App() string { return string(f) + "-portal" }

// Neutral is the face's name in an installation without a brand.
func (f Face) Neutral() brand.Text {
	if f == Partner {
		return brand.Text{"en": "Partner portal", "ru": "Портал партнёра"}
	}
	return brand.Text{"en": "Client portal", "ru": "Портал клиента"}
}

// SessionCookieName is the name of the session's cookie. A browser accepts
// a cookie with the prefix __Host- only from this very host and over HTTPS,
// so a neighbour under the same domain cannot set it.
func (f Face) SessionCookieName() string { return "__Host-" + string(f) + "_session" }

// SessionCookie is the cookie that keeps a guest signed in; an empty value
// removes it.
func (f Face) SessionCookie(value string) *http.Cookie {
	return cookie(f.SessionCookieName(), value, SessionLife)
}

// BrowserCookieName is the name of the cookie a code is bound to.
func (f Face) BrowserCookieName() string { return "__Host-" + string(f) + "_browser" }

// BrowserCookie recognizes a browser: a sign-in code works only where it was
// asked for. It opens nothing by itself and stays after the sign-out.
func (f Face) BrowserCookie(value string) *http.Cookie {
	return cookie(f.BrowserCookieName(), value, BrowserLife)
}

func cookie(name, value string, life time.Duration) *http.Cookie {
	age := int(life / time.Second)
	if value == "" {
		age = -1
	}
	return &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	}
}
