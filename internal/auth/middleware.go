package auth

import (
	"context"
	"errors"
	"net/http"

	"hotel/mobile/internal/platform"
)

type contextKey int

const (
	sessionContextKey contextKey = iota
	userContextKey
)

// UserFromContext returns the authenticated user, if RequireAuth (or another
// middleware) put one there.
func UserFromContext(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userContextKey).(User)
	return user, ok
}

// SessionFromContext returns the current session, if any.
func SessionFromContext(ctx context.Context) (Session, bool) {
	session, ok := ctx.Value(sessionContextKey).(Session)
	return session, ok
}

func withAuthContext(r *http.Request, session Session, user User) *http.Request {
	ctx := context.WithValue(r.Context(), sessionContextKey, session)
	ctx = context.WithValue(ctx, userContextKey, user)
	return r.WithContext(ctx)
}

func withSession(r *http.Request, session Session) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), sessionContextKey, session))
}

// RequireAuth rejects requests without a valid, unexpired, unrevoked session.
func RequireAuth(sessions *SessionService) platform.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, user, err := sessions.SessionFromRequest(r.Context(), r)
			if err != nil {
				if errors.Is(err, ErrSessionInvalid) {
					platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход")
					return
				}
				platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
				return
			}
			next.ServeHTTP(w, withAuthContext(r, session, user))
		})
	}
}

// RequireRole rejects authenticated users whose role differs from role.
func RequireRole(role string) platform.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFromContext(r.Context())
			if !ok {
				platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход")
				return
			}
			if user.Role != role {
				platform.WriteError(w, r, http.StatusForbidden, "forbidden", "Недостаточно прав")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// LoadSession attaches a session when the sid cookie is valid. Unlike
// RequireAuth it never rejects; logout uses it to stay idempotent.
func LoadSession(sessions *SessionService) platform.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, user, err := sessions.SessionFromRequest(r.Context(), r)
			if err == nil {
				next.ServeHTTP(w, withAuthContext(r, session, user))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OriginGuard rejects cross-origin mutating requests when an allow-list is
// configured. Requests without an Origin header (non-browser clients) pass;
// their CSRF protection is the token check. If the allow-list is empty the
// check is skipped and the double-submit token is the only control; production
// deployments should set ALLOWED_ORIGINS.
func OriginGuard(allowed []string) platform.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isMutating(r.Method) {
				origin := r.Header.Get("Origin")
				if origin != "" && !platform.OriginAllowed(allowed, origin) {
					platform.WriteError(w, r, http.StatusForbidden, "origin_forbidden", "Источник запроса не разрешён")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CSRFProtect enforces the X-CSRF-Token double-submit check on mutating
// requests that carry a session. Requests without a session pass: they are
// login/register, protected by OriginGuard and same-site cookies instead.
func CSRFProtect() platform.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isMutating(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			session, ok := SessionFromContext(r.Context())
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			token := r.Header.Get(platform.HeaderCSRF)
			if !CSRFMatches(session, token) {
				platform.WriteError(w, r, http.StatusForbidden, "csrf_failed", "CSRF-токен недействителен")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
