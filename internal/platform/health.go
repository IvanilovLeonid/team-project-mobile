package platform

import (
	"context"
	"net/http"
	"time"
)

// HealthHandler always returns 200: the process is alive.
func HealthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
}

// ReadinessHandler reports whether dependencies are usable. A failing ping
// produces 503; the check is bounded by timeout.
func ReadinessHandler(ping func(context.Context) error, timeout time.Duration) http.Handler {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if ping == nil || ping(ctx) != nil {
			WriteError(w, r, http.StatusServiceUnavailable, "not_ready", "Сервис не готов")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready\n"))
	})
}
