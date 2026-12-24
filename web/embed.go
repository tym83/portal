// Package web holds the built interface. Each face is built apart, so the
// pages of one never reach the visitors of the other.
package web

import (
	"embed"
	"fmt"
	"io/fs"

	"github.com/tym83/portal/internal/face"
)

//go:embed all:dist
var dist embed.FS

// UI is the interface of a face: index.html and assets/.
func UI(f face.Face) (fs.FS, error) {
	sub, err := fs.Sub(dist, "dist/"+string(f))
	if err != nil {
		return nil, fmt.Errorf("interface: %w", err)
	}
	return sub, nil
}
