// Package webui meng-embed hasil build frontend (frontend/dist) ke binary Go,
// sehingga ZTix berjalan sebagai satu binary monolith.
package webui

import (
	"embed"
	"io/fs"
)

// dist/ diisi oleh `make web` (menyalin frontend/dist). File index.html di repo
// hanya placeholder agar backend tetap bisa di-build tanpa frontend.
//
//go:embed all:dist
var dist embed.FS

func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
