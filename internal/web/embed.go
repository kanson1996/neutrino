package web

import (
	"embed"
	"io/fs"
)

//go:embed dist
var files embed.FS

// FS returns the embedded PWA build output.
func FS() fs.FS {
	sub, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
