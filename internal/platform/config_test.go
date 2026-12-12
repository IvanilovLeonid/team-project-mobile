package platform

import (
	"reflect"
	"testing"
	"time"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := LoadConfigFrom(env(map[string]string{
		"DATABASE_URL":    "postgres://user:pass@localhost:5432/db",
		"ALLOWED_ORIGINS": "https://localhost:8080",
	}))
	if err != nil {
		t.Fatalf("LoadConfigFrom: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", cfg.Addr)
	}
	if cfg.SessionTTL != DefaultSessionTTL {
		t.Errorf("SessionTTL = %v, want %v", cfg.SessionTTL, DefaultSessionTTL)
	}
	if !cfg.CookieSecure {
		t.Error("CookieSecure = false, want true by default")
	}
	if len(cfg.AllowedOrigins) != 1 || cfg.AllowedOrigins[0] != "https://localhost:8080" {
		t.Errorf("AllowedOrigins = %v, want [https://localhost:8080]", cfg.AllowedOrigins)
	}
}

func TestLoadConfigRequiresOriginsWhenSecure(t *testing.T) {
	if _, err := LoadConfigFrom(env(map[string]string{
		"DATABASE_URL": "postgres://user:pass@localhost:5432/db",
	})); err == nil {
		t.Fatal("expected an error when COOKIE_SECURE is true and ALLOWED_ORIGINS is empty")
	}
}

func TestLoadConfigRequiresDatabaseURL(t *testing.T) {
	if _, err := LoadConfigFrom(env(nil)); err == nil {
		t.Fatal("expected an error when DATABASE_URL is missing")
	}
}

func TestLoadConfigValidation(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
	}{
		{"bad ttl", map[string]string{"DATABASE_URL": "x", "SESSION_TTL": "soon"}},
		{"negative ttl", map[string]string{"DATABASE_URL": "x", "SESSION_TTL": "-1h"}},
		{"bad bool", map[string]string{"DATABASE_URL": "x", "COOKIE_SECURE": "yes-please"}},
		{"bad origin", map[string]string{"DATABASE_URL": "x", "ALLOWED_ORIGINS": "ftp://example.org"}},
		{"origin with path", map[string]string{"DATABASE_URL": "x", "ALLOWED_ORIGINS": "https://example.org/app"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadConfigFrom(env(tc.values)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestLoadConfigCustomValues(t *testing.T) {
	cfg, err := LoadConfigFrom(env(map[string]string{
		"DATABASE_URL":    "postgres://db",
		"ADDR":            "127.0.0.1:9000",
		"SESSION_TTL":     "2h30m",
		"COOKIE_SECURE":   "false",
		"ALLOWED_ORIGINS": " https://App.Example.org/ , http://localhost:8080,https://app.example.org",
	}))
	if err != nil {
		t.Fatalf("LoadConfigFrom: %v", err)
	}
	if cfg.Addr != "127.0.0.1:9000" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.SessionTTL != 2*time.Hour+30*time.Minute {
		t.Errorf("SessionTTL = %v", cfg.SessionTTL)
	}
	if cfg.CookieSecure {
		t.Error("CookieSecure = true, want false")
	}
	want := []string{"https://app.example.org", "http://localhost:8080"}
	if !reflect.DeepEqual(cfg.AllowedOrigins, want) {
		t.Errorf("AllowedOrigins = %v, want %v", cfg.AllowedOrigins, want)
	}
}

func TestOriginAllowed(t *testing.T) {
	allowed := []string{"https://app.example.org"}
	tests := []struct {
		name   string
		origin string
		want   bool
	}{
		{"empty origin", "", true},
		{"exact", "https://app.example.org", true},
		{"case insensitive host", "https://APP.example.ORG", true},
		{"other host", "https://evil.example", false},
		{"null origin with allow-list", "null", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := OriginAllowed(allowed, tc.origin); got != tc.want {
				t.Errorf("OriginAllowed(%q) = %v, want %v", tc.origin, got, tc.want)
			}
		})
	}
	if !OriginAllowed(nil, "https://anything.example") {
		t.Error("empty allow-list should allow any origin; CSRF relies on the token")
	}
}
