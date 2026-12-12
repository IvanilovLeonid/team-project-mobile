package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"hotel/mobile/internal/platform"
)

func TestRequireAuthReturns401WithoutSession(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	handler := platform.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
		platform.RequestIDMiddleware,
		RequireAuth(env.sessions),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.RemoteAddr = "203.0.113.7:12345"
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if code := errorCode(t, rec); code != "unauthorized" {
		t.Errorf("code = %q", code)
	}
}

func TestRequireRole(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	guest := env.seedUser(t, "guest@example.org", RoleGuest)
	admin := env.seedUser(t, "admin@example.org", RoleAdmin)

	_, guestToken, _, err := env.sessions.Create(context.Background(), guest.ID, "", "")
	if err != nil {
		t.Fatalf("create guest session: %v", err)
	}
	_, adminToken, _, err := env.sessions.Create(context.Background(), admin.ID, "", "")
	if err != nil {
		t.Fatalf("create admin session: %v", err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /admin", platform.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok {
				t.Error("handler has no user in context")
			}
			if user.Role != RoleAdmin {
				t.Errorf("handler user role = %q, want admin", user.Role)
			}
			w.WriteHeader(http.StatusOK)
		}),
		RequireAuth(env.sessions),
		RequireRole(RoleAdmin),
	))
	handler := platform.Chain(mux, platform.RequestIDMiddleware)

	request := func(token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.RemoteAddr = "203.0.113.7:12345"
		if token != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
		}
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := request(""); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous status = %d, want 401", rec.Code)
	}
	if rec := request(guestToken); rec.Code != http.StatusForbidden {
		t.Errorf("guest status = %d, want 403", rec.Code)
	}
	if code := errorCode(t, request(guestToken)); code != "forbidden" {
		t.Errorf("guest code = %q", code)
	}
	if rec := request(adminToken); rec.Code != http.StatusOK {
		t.Errorf("admin status = %d, want 200", rec.Code)
	}
}

func TestCSRFProtectPassesWithoutSession(t *testing.T) {
	handler := platform.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }),
		platform.RequestIDMiddleware,
		CSRFProtect(),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
}

func TestClientIPValidation(t *testing.T) {
	tests := []struct {
		remote string
		want   string
	}{
		{"203.0.113.7:12345", "203.0.113.7"},
		{"[2001:db8::1]:443", "2001:db8::1"},
		{"not-an-ip:12345", ""},
		{"", ""},
	}
	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = tc.remote
		if got := clientIP(req); got != tc.want {
			t.Errorf("clientIP(%q) = %q, want %q", tc.remote, got, tc.want)
		}
	}
}

func TestOriginGuardAllowsSafeMethods(t *testing.T) {
	handler := platform.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }),
		platform.RequestIDMiddleware,
		OriginGuard([]string{"https://app.example"}),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://evil.example")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET with foreign origin status = %d, want 200", rec.Code)
	}
}
