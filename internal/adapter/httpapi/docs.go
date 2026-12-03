package httpapi

import (
	"io/fs"
	"net/http"
	"path"
)

func docsHandler(docs fs.FS) http.Handler {
	files := http.StripPrefix("/docs", http.FileServerFS(docs))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Ext(r.URL.Path) == ".yaml" {
			w.Header().Set("Content-Type", "application/yaml")
		}
		files.ServeHTTP(w, r)
	})
}
