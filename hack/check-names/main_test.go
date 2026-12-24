package main

import (
	"slices"
	"testing"
)

func TestCheck(t *testing.T) {
	forbidden, err := compile(list)
	if err != nil {
		t.Fatal(err)
	}
	// The names are assembled here, so that this file passes the check.
	product, company, module := "Ae"+"market", "Æ"+"NIX", "github.com/aenix-io/aemarket"
	for _, c := range []struct {
		name, file, text string
		want             []string
	}{
		{"a neutral text", "web/texts.ts", "Портал клиента", nil},
		{"a product in a text", "web/texts.ts", "one\nOpen " + product + " again", []string{`web/texts.ts:2: "` + product + `"`}},
		{"a company in any case", "README.md", company, []string{`README.md:1: "` + company + `"`}},
		{"the module's import", "a.go", `import "` + module + `/pkg/platform/brand"`, nil},
		{"the import and the name on one line", "a.go", `"` + module + `/x" // ` + product, []string{`a.go:1: "` + product + `"`}},
		{"another module of the company", "a.go", `"github.com/ae` + `nix-io/other"`, []string{`a.go:1: "ae` + `nix"`}},
		{"a file's name", product + ".svg", "", []string{product + `.svg: the file's name has "` + product + `"`}},
		{"a font", "a.woff2", "\x00" + product, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := check(forbidden, c.file, []byte(c.text)); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
	if _, err := compile("# nothing\n"); err == nil {
		t.Error("an empty list passed")
	}
}
