package public

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/brand"
	"golang.org/x/text/language"
)

// Languages are the languages of the interface; the first is for visitors
// whose browser asks for none of them.
var Languages = []string{"en", "ru"}

var matcher = language.NewMatcher([]language.Tag{language.English, language.Russian})

// headMark is the place in index.html where the server puts the title, the
// brand and what the interface needs at the start.
const headMark = "<!--portal:head-->"

const langMark = `<html lang="en">`

// boot is what the interface knows before its first request.
type boot struct {
	Face  string            `json:"face"`
	Lang  string            `json:"lang"`
	Names map[string]string `json:"names"`
	// Company is the installation's company, "" when it is not named.
	Company string `json:"company"`
	Logo    bool   `json:"logo"`
}

// renderPages fills the page in for each language at the start.
func renderPages(c Config) (map[string][]byte, error) {
	raw, err := fs.ReadFile(c.UI, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the interface is not built into this program: run make web and build it again")
	}
	if err != nil {
		return nil, fmt.Errorf("interface: %w", err)
	}
	for _, mark := range []string{headMark, langMark} {
		if bytes.Count(raw, []byte(mark)) != 1 {
			return nil, fmt.Errorf("interface: index.html must have %s once", mark)
		}
	}
	names := map[string]string{}
	for _, l := range Languages {
		names[l] = c.Brand.Name(c.Face.App(), l, c.Face.Neutral())
	}
	pages := map[string][]byte{}
	for _, l := range Languages {
		// encoding/json escapes <, > and &, so the text cannot end the element.
		data, err := json.Marshal(boot{
			Face: string(c.Face), Lang: l, Names: names, Company: c.Brand.Company, Logo: c.Brand.Logo(false) != nil,
		})
		if err != nil {
			return nil, fmt.Errorf("interface: %w", err)
		}
		head := "<title>" + html.EscapeString(names[l]) + "</title>\n" +
			`<link rel="icon" href="/brand/icon">` + "\n" +
			`<link rel="stylesheet" href="/brand/style.css">` + "\n" +
			`<script type="application/json" id="boot">` + string(data) + "</script>"
		pages[l] = []byte(strings.NewReplacer(headMark, head, langMark, `<html lang="`+l+`">`).Replace(string(raw)))
	}
	return pages, nil
}

func acceptsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// home is the first page. A guest of one organization goes straight to its
// screen, so the page itself can show the sign-in at once.
func (s *server) home(w http.ResponseWriter, r *http.Request) {
	x, err := s.sessionOf(r.Context(), s.secret(r))
	if err == nil && len(x.Organizations) == 1 {
		http.Redirect(w, r, "/w/"+x.Organizations[0].Key, http.StatusSeeOther)
		return
	}
	s.page(w, r, http.StatusOK)
}

func (s *server) page(w http.ResponseWriter, r *http.Request, status int) {
	_, i := language.MatchStrings(matcher, r.Header.Get("Accept-Language"))
	w.Header().Set("Vary", "Accept-Language")
	w.Header().Set("Content-Language", Languages[i])
	s.write(w, r, answer{status, "text/html; charset=utf-8", s.pages[Languages[i]]})
}

// readAssets reads the built files by name.
func readAssets(ui fs.FS) (map[string][]byte, error) {
	names, err := fs.Glob(ui, "assets/*")
	if err != nil {
		return nil, fmt.Errorf("interface: %w", err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		if files[path.Base(name)], err = fs.ReadFile(ui, name); err != nil {
			return nil, fmt.Errorf("interface: %w", err)
		}
	}
	return files, nil
}

// asset serves a built file. Its name carries a hash of its content, so a
// browser may keep it for good.
func (s *server) asset(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	raw, ok := s.assets[name]
	if !ok {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	s.write(w, r, answer{http.StatusOK, mime.TypeByExtension(path.Ext(name)), raw})
}

// brandCache keeps the brand in a browser for five minutes: it changes with
// the installation's file, not with the program.
const brandCache = "public, max-age=300"

func (s *server) style(w http.ResponseWriter, r *http.Request) {
	vars := func(accent string) string {
		return "--accent: " + accent + "; --on-accent: " + brand.OnAccent(accent) + ";"
	}
	a := s.Brand.Accent
	w.Header().Set("Cache-Control", brandCache)
	s.write(w, r, answer{
		http.StatusOK, "text/css; charset=utf-8",
		[]byte(":root { " + vars(a.Light) + " }\n@media (prefers-color-scheme: dark) { :root { " + vars(a.Dark) + " } }\n"),
	})
}

func (s *server) logo(w http.ResponseWriter, r *http.Request) {
	theme := r.PathValue("theme")
	if theme != "light" && theme != "dark" {
		s.notFound(w, r)
		return
	}
	s.image(w, r, s.Brand.Logo(theme == "dark"))
}

// neutralIcon is the icon of an installation without its own: an open door
// in the accent colour.
const neutralIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="7" fill="%s"/>` +
	`<path d="M10 25V8h12v17M7 25h18" fill="none" stroke="%s" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>` +
	`<circle cx="18" cy="17" r="1.5" fill="%[2]s"/></svg>`

func (s *server) icon(w http.ResponseWriter, r *http.Request) {
	icon := s.Brand.Icon
	if icon == nil {
		accent := s.Brand.Accent.Light
		icon = &brand.Image{Type: "image/svg+xml", Data: fmt.Appendf(nil, neutralIcon, accent, brand.OnAccent(accent))}
	}
	s.image(w, r, icon)
}

// image serves a picture of the brand. The policy keeps a script inside an
// SVG from running when the picture is opened by itself.
func (s *server) image(w http.ResponseWriter, r *http.Request, x *brand.Image) {
	if x == nil {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Cache-Control", brandCache)
	s.write(w, r, answer{http.StatusOK, x.Type, x.Data})
}
