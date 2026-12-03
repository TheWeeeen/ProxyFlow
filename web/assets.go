package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:dist
var bundled embed.FS

func Handler() http.Handler {
	files, _ := fs.Sub(bundled, "dist")
	assets := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if !validAsset(r.URL.Path) {
				http.NotFound(w, r)
				return
			}
		} else if _, err := fs.Stat(files, "index.html"); err != nil {
			http.Error(w, "Dashboard bundle is unavailable. Build web before building ProxyFlow.", http.StatusServiceUnavailable)
			return
		}
		assets.ServeHTTP(w, r)
	})
}

func validAsset(path string) bool {
	return len(path) > len("/assets/") && path[:len("/assets/")] == "/assets/"
}
