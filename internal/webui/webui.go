// Package webui serves the embedded, public interface assets.
package webui

import (
	"embed"
	"net/http"
)

//go:embed index.html assets/app.css assets/app.js
var assets embed.FS

// Handler serves only the three public interface resources.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path {
			http.NotFound(w, r)
			return
		}
		name, contentType := "", ""
		switch r.URL.Path {
		case "/":
			name, contentType = "index.html", "text/html; charset=utf-8"
		case "/assets/app.css":
			name, contentType = "assets/app.css", "text/css; charset=utf-8"
		case "/assets/app.js":
			name, contentType = "assets/app.js", "text/javascript; charset=utf-8"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := assets.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}
