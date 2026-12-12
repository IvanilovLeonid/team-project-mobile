//go:build integration

package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hotel/mobile/internal/platform"
	"hotel/mobile/migrations"
)

// TestPostgresRepository runs the real store against PostgreSQL. Run it with:
//
//	TEST_DATABASE_URL=postgres://... go test -tags integration ./internal/auth
//
// It is skipped when no database URL is available, so unit tests never need a
// database.
func TestPostgresRepository(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL or DATABASE_URL to run integration tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	if _, err := platform.RunMigrations(ctx, pool, migrations.FS, nil); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	// Applying the same embedded migrations twice must be a no-op.
	applied, err := platform.RunMigrations(ctx, pool, migrations.FS, nil)
	if err != nil {
		t.Fatalf("second migrations run: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("second migrations run applied %v, want none", applied)
	}

	repo := NewPostgres(pool)
	id, err := NewID()
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	email := "integration-" + id + "@example.org"
	user := User{
		ID:           id,
		Email:        email,
		PasswordHash: seededHash(),
		Role:         RoleGuest,
		CreatedAt:    time.Now().UTC(),
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM audit_log WHERE entity_id = $1`, id)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM users WHERE id = $1::uuid`, id)
	}()

	if err := repo.CreateUser(ctx, user); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("duplicate CreateUser error = %v, want ErrEmailTaken", err)
	}

	loaded, err := repo.UserByEmail(ctx, email)
	if err != nil {
		t.Fatalf("UserByEmail: %v", err)
	}
	if loaded.ID != id || loaded.PasswordHash != user.PasswordHash {
		t.Fatalf("loaded user = %+v", loaded)
	}

	service := NewSessionService(repo, time.Hour, time.Now)
	session, token, csrf, err := service.Create(ctx, user.ID, "203.0.113.9", "integration-test")
	if err != nil {
		t.Fatalf("Create session: %v", err)
	}
	if !CSRFMatches(session, csrf) {
		t.Fatal("CSRF hash mismatch after reading the session from PostgreSQL")
	}
	resolved, resolvedUser, err := service.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if resolved.ID != session.ID || resolvedUser.ID != user.ID {
		t.Fatalf("Authenticate returned session %q user %q", resolved.ID, resolvedUser.ID)
	}

	if err := service.Revoke(ctx, session.ID); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, _, err := service.Authenticate(ctx, token); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("Authenticate after revoke error = %v, want ErrSessionInvalid", err)
	}

	if err := repo.AppendAudit(ctx, AuditEntry{
		ActorID:   &user.ID,
		Action:    "integration.test",
		Entity:    "user",
		EntityID:  &user.ID,
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("AppendAudit: %v", err)
	}
}
