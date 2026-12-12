package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository is the persistence seam used by handlers and services. Unit tests
// provide an in-memory fake; production uses Postgres.
type Repository interface {
	CreateUser(ctx context.Context, user User) error
	UserByEmail(ctx context.Context, email string) (User, error)
	UserByID(ctx context.Context, id string) (User, error)
	CreateSession(ctx context.Context, session Session) error
	SessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, error)
	RevokeSession(ctx context.Context, sessionID string, at time.Time) error
	RevokeUserSessions(ctx context.Context, userID string, at time.Time) error
	AppendAudit(ctx context.Context, entry AuditEntry) error
}

// Postgres is the pgx implementation of Repository. All SQL is parameterised.
type Postgres struct {
	pool *pgxpool.Pool
}

// NewPostgres wraps a connection pool.
func NewPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Ping checks database availability for /readyz.
func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

// CreateUser inserts a user. A unique-violation on email maps to ErrEmailTaken.
func (p *Postgres) CreateUser(ctx context.Context, user User) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO users (id, email, password_hash, role, created_at)
		VALUES ($1::uuid, $2, $3, $4, $5)`,
		user.ID, user.Email, user.PasswordHash, user.Role, user.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrEmailTaken
		}
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// UserByEmail loads a user by normalised email.
func (p *Postgres) UserByEmail(ctx context.Context, email string) (User, error) {
	return p.scanUser(p.pool.QueryRow(ctx, `
		SELECT id::text, email, password_hash, role, created_at, disabled_at
		FROM users WHERE email = $1`, email))
}

// UserByID loads a user by UUID.
func (p *Postgres) UserByID(ctx context.Context, id string) (User, error) {
	return p.scanUser(p.pool.QueryRow(ctx, `
		SELECT id::text, email, password_hash, role, created_at, disabled_at
		FROM users WHERE id = $1::uuid`, id))
}

func (p *Postgres) scanUser(row pgx.Row) (User, error) {
	var user User
	var disabled pgtype.Timestamptz
	err := row.Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Role, &user.CreatedAt, &disabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load user: %w", err)
	}
	if disabled.Valid {
		at := disabled.Time
		user.DisabledAt = &at
	}
	return user, nil
}

// CreateSession inserts a session row. Only token and CSRF hashes are stored.
func (p *Postgres) CreateSession(ctx context.Context, session Session) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, csrf_hash, created_at, expires_at, ip, user_agent)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, NULLIF($7::text, '')::inet, $8)`,
		session.ID, session.UserID, session.TokenHash, session.CSRFHash,
		session.CreatedAt, session.ExpiresAt, session.IP, nullIfEmpty(session.UserAgent))
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// SessionByTokenHash loads a session by the SHA-256 digest of its token.
func (p *Postgres) SessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, error) {
	var session Session
	var revoked pgtype.Timestamptz
	err := p.pool.QueryRow(ctx, `
		SELECT id::text, user_id::text, token_hash, csrf_hash, created_at, expires_at, revoked_at
		FROM sessions WHERE token_hash = $1`, tokenHash).
		Scan(&session.ID, &session.UserID, &session.TokenHash, &session.CSRFHash,
			&session.CreatedAt, &session.ExpiresAt, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("load session: %w", err)
	}
	if revoked.Valid {
		at := revoked.Time
		session.RevokedAt = &at
	}
	return session, nil
}

// RevokeSession marks one session revoked. Missing or already-revoked sessions
// are not an error, which keeps logout idempotent.
func (p *Postgres) RevokeSession(ctx context.Context, sessionID string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = $2
		WHERE id = $1::uuid AND revoked_at IS NULL`, sessionID, at)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// RevokeUserSessions revokes every active session of a user.
func (p *Postgres) RevokeUserSessions(ctx context.Context, userID string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = $2
		WHERE user_id = $1::uuid AND revoked_at IS NULL`, userID, at)
	if err != nil {
		return fmt.Errorf("revoke user sessions: %w", err)
	}
	return nil
}

// AppendAudit adds one audit row.
func (p *Postgres) AppendAudit(ctx context.Context, entry AuditEntry) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO audit_log (actor_id, action, entity, entity_id, ip, created_at)
		VALUES ($1::uuid, $2, $3, $4, NULLIF($5::text, '')::inet, $6)`,
		nullIfEmptyPtr(entry.ActorID), entry.Action, entry.Entity,
		nullIfEmptyPtr(entry.EntityID), nullIfEmptyPtr(entry.IP), entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	return nil
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullIfEmptyPtr(value *string) any {
	if value == nil || *value == "" {
		return nil
	}
	return *value
}
