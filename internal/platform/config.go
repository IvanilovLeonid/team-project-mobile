// Package platform contains infrastructure concerns shared by the API:
// configuration, HTTP middleware, request IDs, rate limiting, health checks
// and the migration runner. It must not depend on the auth or domain packages.
package platform

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// DefaultSessionTTL is used when SESSION_TTL is not set.
const DefaultSessionTTL = 168 * time.Hour

// Config is the validated runtime configuration of the API.
type Config struct {
	Addr           string
	DatabaseURL    string
	SessionTTL     time.Duration
	CookieSecure   bool
	AllowedOrigins []string
}

// LoadConfig reads configuration from the process environment.
func LoadConfig() (Config, error) {
	return LoadConfigFrom(os.Getenv)
}

// LoadConfigFrom reads configuration through getenv. It exists so unit tests
// can supply a map-backed environment without touching the process.
func LoadConfigFrom(getenv func(string) string) (Config, error) {
	cfg := Config{
		Addr:         strings.TrimSpace(getenv("ADDR")),
		DatabaseURL:  strings.TrimSpace(getenv("DATABASE_URL")),
		SessionTTL:   DefaultSessionTTL,
		CookieSecure: true,
	}
	if cfg.Addr == "" {
		cfg.Addr = ":8080"
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if raw := strings.TrimSpace(getenv("SESSION_TTL")); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("SESSION_TTL: %w", err)
		}
		if ttl <= 0 {
			return Config{}, fmt.Errorf("SESSION_TTL must be positive")
		}
		cfg.SessionTTL = ttl
	}
	if raw := strings.TrimSpace(getenv("COOKIE_SECURE")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("COOKIE_SECURE: %w", err)
		}
		cfg.CookieSecure = value
	}
	origins, err := ParseOrigins(getenv("ALLOWED_ORIGINS"))
	if err != nil {
		return Config{}, err
	}
	// Secure deployments must name their browser origins: login/register rely
	// on OriginGuard, while session-bearing requests also require a CSRF token.
	if cfg.CookieSecure && len(origins) == 0 {
		return Config{}, fmt.Errorf("ALLOWED_ORIGINS is required when COOKIE_SECURE=true")
	}
	cfg.AllowedOrigins = origins
	return cfg, nil
}

// AllowsOrigin reports whether an Origin header value is allowed.
//
// An empty Origin (non-browser client) is always accepted. If no allow-list is
// configured, any Origin is accepted: CSRF protection then relies on the
// double-submit token. Production deployments should configure ALLOWED_ORIGINS.
func (c Config) AllowsOrigin(origin string) bool {
	return OriginAllowed(c.AllowedOrigins, origin)
}

// ParseOrigins parses a comma-separated ALLOWED_ORIGINS value. Entries are
// normalised to scheme://host and duplicates are dropped. An empty value
// produces an empty slice.
func ParseOrigins(raw string) ([]string, error) {
	var origins []string
	seen := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		origin, err := NormalizeOrigin(part)
		if err != nil {
			return nil, fmt.Errorf("ALLOWED_ORIGINS: %w", err)
		}
		if _, ok := seen[origin]; ok {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	return origins, nil
}

// NormalizeOrigin validates and normalises a single origin value.
func NormalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid origin %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("invalid origin %q: scheme must be http or https", raw)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("invalid origin %q", raw)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("invalid origin %q: path is not allowed", raw)
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}

// OriginAllowed implements the allow-list check. An empty origin is allowed;
// an empty allow-list allows every origin (see Config.AllowsOrigin).
func OriginAllowed(allowed []string, origin string) bool {
	if strings.TrimSpace(origin) == "" {
		return true
	}
	if len(allowed) == 0 {
		return true
	}
	normalized, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}
	for _, candidate := range allowed {
		if candidate == normalized {
			return true
		}
	}
	return false
}
