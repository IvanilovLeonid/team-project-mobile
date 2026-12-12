// Package auth implements authentication, server-side sessions, CSRF
// protection and role-based authorization for the API.
package auth

import (
	"errors"
	"time"
)

// Roles supported by the users.role check constraint.
const (
	RoleGuest = "guest"
	RoleAdmin = "admin"
)

// Repository and service errors. Handlers translate these into HTTP statuses;
// they never carry passwords or tokens.
var (
	ErrNotFound           = errors.New("not found")
	ErrEmailTaken         = errors.New("email already registered")
	ErrSessionInvalid     = errors.New("session invalid")
	ErrInvalidCredentials = errors.New("invalid credentials")
)

// User is the persistence model. PasswordHash is never serialised.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string
	CreatedAt    time.Time
	DisabledAt   *time.Time
}

// Disabled reports whether the account may no longer authenticate.
func (u User) Disabled() bool { return u.DisabledAt != nil }

// PublicUser is the safe projection returned by the API.
type PublicUser struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Public strips secrets from the user.
func (u User) Public() PublicUser {
	return PublicUser{ID: u.ID, Email: u.Email, Role: u.Role}
}

// Session is the persistence model for a server-side session. Only hashes of
// the session and CSRF tokens are stored.
type Session struct {
	ID        string
	UserID    string
	TokenHash []byte
	CSRFHash  []byte
	CreatedAt time.Time
	ExpiresAt time.Time
	RevokedAt *time.Time
	IP        string
	UserAgent string
}

// Revoked reports whether the session was explicitly revoked.
func (s Session) Revoked() bool { return s.RevokedAt != nil }

// Expired reports whether the session is no longer valid at now.
func (s Session) Expired(now time.Time) bool { return !now.Before(s.ExpiresAt) }

// AuditEntry is one row of the append-only audit log. ActorID and EntityID are
// optional; IP is optional because RemoteAddr may be unavailable.
type AuditEntry struct {
	ActorID   *string
	Action    string
	Entity    string
	EntityID  *string
	IP        *string
	CreatedAt time.Time
}

// AuthResponse is the body of register, login and me.
type AuthResponse struct {
	User      PublicUser `json:"user"`
	CSRFToken string     `json:"csrf_token,omitempty"`
}
