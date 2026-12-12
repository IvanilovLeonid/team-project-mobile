package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebRoutes(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux)
	for _, path := range []string{"/", "/app.js", "/api.js", "/style.css", "/room.svg", "/lake.svg"} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		if res.Code != 200 || res.Body.Len() == 0 || !strings.Contains(res.Header().Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s: status %d, headers %v", path, res.Code, res.Header())
		}
	}
	for _, path := range []string{"/api/v1/unknown", "/web.go", "/engine.wasm", "/web/"} {
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		if res.Code != 404 {
			t.Errorf("%s: status %d", path, res.Code)
		}
	}
}
