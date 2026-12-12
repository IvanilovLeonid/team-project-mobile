package app

import (
	"embed"
	"net/http"
)

//go:embed web/*.html web/*.js web/*.css web/*.svg
var assets embed.FS

func RegisterRoutes(mux *http.ServeMux) {
	entries, err := assets.ReadDir("web")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		route := "/" + name
		if name == "index.html" {
			route = "/{$}"
		}
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, assets, "web/"+name)
		})
	}
}
