package platform

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestIDMiddleware(t *testing.T) {
	var seen string
	handler := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	header := rec.Header().Get(HeaderRequestID)
	if header == "" {
		t.Fatal("response is missing X-Request-ID")
	}
	if seen != header {
		t.Fatalf("context request ID = %q, header = %q", seen, header)
	}
}

func TestSecurityHeaders(t *testing.T) {
	tests := []struct {
		name         string
		cookieSecure bool
		wantHSTS     bool
	}{
		{"secure", true, true},
		{"local http", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler := SecurityHeadersMiddleware(tc.cookieSecure)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

			want := map[string]string{
				"X-Content-Type-Options":  "nosniff",
				"Referrer-Policy":         "no-referrer",
				"X-Frame-Options":         "DENY",
				"Content-Security-Policy": "default-src 'none'",
				"Cache-Control":           "no-store",
			}
			for key, value := range want {
				if got := rec.Header().Get(key); got != value {
					t.Errorf("%s = %q, want %q", key, got, value)
				}
			}
			if got := rec.Header().Get("Strict-Transport-Security"); (got != "") != tc.wantHSTS {
				t.Errorf("Strict-Transport-Security = %q, wantHSTS=%v", got, tc.wantHSTS)
			}
		})
	}
}

func TestRecoveryMiddleware(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	handler := Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }),
		RequestIDMiddleware,
		RecoveryMiddleware(logger),
	)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if body.Code != "internal_error" {
		t.Errorf("code = %q", body.Code)
	}
	if body.RequestID == "" {
		t.Error("error body has no request_id")
	}
}

func TestBodyLimitAndDecodeJSON(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /decode", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		err := DecodeJSON(r, &body)
		switch {
		case errors.Is(err, ErrBodyTooLarge):
			WriteError(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "too large")
		case errors.Is(err, ErrUnsupportedMediaType):
			WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "bad type")
		case err != nil:
			WriteError(w, r, http.StatusBadRequest, "invalid_json", "bad json")
		default:
			WriteJSON(w, http.StatusOK, body)
		}
	})
	handler := Chain(mux, RequestIDMiddleware, BodyLimitMiddleware(DefaultBodyLimit))

	t.Run("too large", func(t *testing.T) {
		payload := `{"name":"` + strings.Repeat("a", int(DefaultBodyLimit)) + `"}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/decode", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want 413", rec.Code)
		}
	})

	t.Run("unknown field", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/decode", strings.NewReader(`{"name":"x","extra":1}`))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("wrong content type", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/decode", strings.NewReader(`{"name":"x"}`))
		req.Header.Set("Content-Type", "text/plain")
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("status = %d, want 415", rec.Code)
		}
	})

	t.Run("valid", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/decode", strings.NewReader(`{"name":"x"}`))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
}

func TestLoggingMiddlewareDoesNotLogBody(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buffer, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 {
				switch attr.Key {
				case slog.TimeKey:
					attr.Key = "ts"
				case slog.MessageKey:
					attr.Key = "message"
				}
			}
			return attr
		},
	}))
	handler := Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) }),
		RequestIDMiddleware,
		LoggingMiddleware(logger),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@b.c","password":"hunter2"}`))
	handler.ServeHTTP(rec, req)

	logs := buffer.String()
	for _, field := range []string{`"ts"`, `"level"`, `"message"`, `"request_id"`, `"status":201`} {
		if !strings.Contains(logs, field) {
			t.Errorf("log line is missing %s: %s", field, logs)
		}
	}
	if strings.Contains(logs, "hunter2") || strings.Contains(logs, "a@b.c") {
		t.Fatalf("log line contains request data: %s", logs)
	}
}
