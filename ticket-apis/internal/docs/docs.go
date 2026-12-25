// Package docs serves openapi.yaml as a Swagger page, in development only.
package docs

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed openapi.yaml
var OpenAPI []byte

// ui holds index.html, which is ours, and files copied unchanged from
// swagger-ui-dist 5.36.0.
//
//go:embed ui
var ui embed.FS

// Register adds /docs, its files and /docs/openapi.yaml.
func Register(mux *http.ServeMux) {
	files, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err) // cannot happen: the folder is compiled in
	}
	mux.HandleFunc("GET /docs", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, files, "index.html")
	})
	mux.Handle("GET /docs/", http.StripPrefix("/docs/", http.FileServerFS(files)))
	mux.HandleFunc("GET /docs/openapi.yaml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
		w.Write(OpenAPI)
	})
}
