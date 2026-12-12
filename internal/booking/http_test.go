package booking

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hotel/mobile/internal/auth"
)

func TestBookingAuthentication(t *testing.T) {
	now := func() time.Time { return time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) }
	mux := http.NewServeMux()
	RegisterRoutes(mux, nil, auth.NewSessionService(nil, time.Hour, now), nil, now)
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/v1/bookings"},
		{"GET", "/api/v1/bookings"},
		{"POST", "/api/v1/bookings/unknown/cancel"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != 401 {
			t.Errorf("%s %s: %d", tc.method, tc.path, w.Code)
		}
	}
}
