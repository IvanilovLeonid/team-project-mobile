package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Cookie and header names.
const (
	SessionCookieName = "sid"
	CSRFCookieName    = "csrf"

	SessionTokenBytes = 32
	CSRFTokenBytes    = 32
)

// HashToken returns the SHA-256 digest of an opaque token. Only this digest is
// stored in the database.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// NewToken generates n random bytes and returns the base64url token together
// with its SHA-256 digest.
func NewToken(n int) (string, []byte, error) {
	if n <= 0 {
		return "", nil, fmt.Errorf("token size must be positive")
	}
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	return token, HashToken(token), nil
}

// NewID returns a random UUID v4 string. IDs are generated in Go so the
// database schema needs no uuid-ossp or pgcrypto extension.
func NewID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate id: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40 // version 4
	raw[8] = (raw[8] & 0x3f) | 0x80 // RFC 4122 variant
	encoded := hex.EncodeToString(raw[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:32], nil
}

// SessionService creates, validates and revokes server-side sessions.
type SessionService struct {
	repo Repository
	ttl  time.Duration
	now  func() time.Time
}

// NewSessionService constructs a service. A nil clock means time.Now.
func NewSessionService(repo Repository, ttl time.Duration, now func() time.Time) *SessionService {
	if now == nil {
		now = time.Now
	}
	return &SessionService{repo: repo, ttl: ttl, now: now}
}

// TTL returns the configured session lifetime.
func (s *SessionService) TTL() time.Duration { return s.ttl }

// Now returns the service clock truncated to UTC.
func (s *SessionService) Now() time.Time { return s.now().UTC() }

// Create stores a new session and returns it together with the plaintext
// session and CSRF tokens. Callers must only put these values into cookies.
func (s *SessionService) Create(ctx context.Context, userID, ip, userAgent string) (Session, string, string, error) {
	token, tokenHash, err := NewToken(SessionTokenBytes)
	if err != nil {
		return Session{}, "", "", err
	}
	csrf, csrfHash, err := NewToken(CSRFTokenBytes)
	if err != nil {
		return Session{}, "", "", err
	}
	id, err := NewID()
	if err != nil {
		return Session{}, "", "", err
	}
	now := s.Now()
	session := Session{
		ID:        id,
		UserID:    userID,
		TokenHash: tokenHash,
		CSRFHash:  csrfHash,
		CreatedAt: now,
		ExpiresAt: now.Add(s.ttl),
		IP:        ip,
		UserAgent: userAgent,
	}
	if err := s.repo.CreateSession(ctx, session); err != nil {
		return Session{}, "", "", err
	}
	return session, token, csrf, nil
}

// Authenticate resolves a plaintext session token to a session and an enabled
// user. Any unusable session is reported as ErrSessionInvalid.
func (s *SessionService) Authenticate(ctx context.Context, token string) (Session, User, error) {
	if token == "" {
		return Session{}, User{}, ErrSessionInvalid
	}
	session, err := s.repo.SessionByTokenHash(ctx, HashToken(token))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Session{}, User{}, ErrSessionInvalid
		}
		return Session{}, User{}, err
	}
	if session.Revoked() || session.Expired(s.Now()) {
		return Session{}, User{}, ErrSessionInvalid
	}
	user, err := s.repo.UserByID(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Session{}, User{}, ErrSessionInvalid
		}
		return Session{}, User{}, err
	}
	if user.Disabled() {
		return Session{}, User{}, ErrSessionInvalid
	}
	return session, user, nil
}

// SessionFromRequest reads the sid cookie and authenticates it.
func (s *SessionService) SessionFromRequest(ctx context.Context, r *http.Request) (Session, User, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return Session{}, User{}, ErrSessionInvalid
	}
	return s.Authenticate(ctx, cookie.Value)
}

// Revoke marks a session as revoked. It is safe to call more than once.
func (s *SessionService) Revoke(ctx context.Context, sessionID string) error {
	return s.repo.RevokeSession(ctx, sessionID, s.Now())
}

// CSRFMatches compares a plaintext CSRF token with the hash stored in a
// session in constant time.
func CSRFMatches(session Session, token string) bool {
	if token == "" || len(session.CSRFHash) == 0 {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], session.CSRFHash) == 1
}
