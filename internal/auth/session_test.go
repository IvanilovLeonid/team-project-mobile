package auth

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"
)

func TestNewTokenAndHash(t *testing.T) {
	token, hash, err := NewToken(SessionTokenBytes)
	if err != nil {
		t.Fatalf("NewToken: %v", err)
	}
	if len(token) != 43 {
		t.Errorf("token length = %d, want 43 (32 bytes base64url)", len(token))
	}
	if len(hash) != 32 {
		t.Errorf("hash length = %d, want 32", len(hash))
	}
	if string(hash) != string(HashToken(token)) {
		t.Error("NewToken hash does not match HashToken")
	}
	other, _, err := NewToken(SessionTokenBytes)
	if err != nil {
		t.Fatalf("NewToken: %v", err)
	}
	if token == other {
		t.Error("two tokens are identical")
	}
	if _, _, err := NewToken(0); err == nil {
		t.Error("NewToken(0) should fail")
	}
}

func TestNewIDIsUUIDv4(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := make(map[string]bool)
	for i := 0; i < 20; i++ {
		id, err := NewID()
		if err != nil {
			t.Fatalf("NewID: %v", err)
		}
		if !pattern.MatchString(id) {
			t.Fatalf("NewID = %q, not a UUID v4", id)
		}
		if seen[id] {
			t.Fatalf("duplicate ID %q", id)
		}
		seen[id] = true
	}
}

func TestSessionLifecycle(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	service := NewSessionService(repo, time.Hour, clock)
	user := User{ID: "11111111-1111-4111-8111-111111111111", Email: "guest@example.org", Role: RoleGuest, CreatedAt: now}
	if err := repo.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	session, token, csrf, err := service.Create(context.Background(), user.ID, "203.0.113.7", "test-agent")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if token == "" || csrf == "" {
		t.Fatal("Create returned empty tokens")
	}
	if !CSRFMatches(session, csrf) {
		t.Fatal("CSRFMatches returned false for the issued token")
	}
	if CSRFMatches(session, "wrong") {
		t.Fatal("CSRFMatches returned true for a wrong token")
	}

	resolved, resolvedUser, err := service.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if resolved.ID != session.ID || resolvedUser.ID != user.ID {
		t.Fatalf("Authenticate returned session %q user %q", resolved.ID, resolvedUser.ID)
	}

	if _, _, err := service.Authenticate(context.Background(), "unknown-token"); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("Authenticate(unknown) error = %v, want ErrSessionInvalid", err)
	}

	// Expiry.
	now = now.Add(61 * time.Minute)
	if _, _, err := service.Authenticate(context.Background(), token); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("Authenticate(expired) error = %v, want ErrSessionInvalid", err)
	}

	// A fresh session can be revoked.
	now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	second, secondToken, _, err := service.Create(context.Background(), user.ID, "", "")
	if err != nil {
		t.Fatalf("Create second: %v", err)
	}
	if err := service.Revoke(context.Background(), second.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := service.Authenticate(context.Background(), secondToken); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("Authenticate(revoked) error = %v, want ErrSessionInvalid", err)
	}
}

func TestAuthenticateRejectsDisabledUser(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	service := NewSessionService(repo, time.Hour, func() time.Time { return now })
	disabledAt := now.Add(-time.Hour)
	user := User{
		ID:         "22222222-2222-4222-8222-222222222222",
		Email:      "blocked@example.org",
		Role:       RoleGuest,
		CreatedAt:  now,
		DisabledAt: &disabledAt,
	}
	if err := repo.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	_, token, _, err := service.Create(context.Background(), user.ID, "", "")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, _, err := service.Authenticate(context.Background(), token); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("Authenticate(disabled user) error = %v, want ErrSessionInvalid", err)
	}
}
