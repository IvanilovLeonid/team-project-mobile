package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hotel/mobile/internal/platform"
)

// HandlerOptions configures the auth HTTP handlers.
type HandlerOptions struct {
	CookieSecure   bool
	AllowedOrigins []string
	Logger         *slog.Logger
	Limiter        *platform.RateLimiter
	Now            func() time.Time
}

// Handler exposes auth endpoints and owns the login/register rate limiter.
type Handler struct {
	repo     Repository
	sessions *SessionService
	logger   *slog.Logger
	limiter  *platform.RateLimiter
	now      func() time.Time
	options  HandlerOptions
}

// NewHandler constructs an auth handler.
func NewHandler(repo Repository, sessions *SessionService, options HandlerOptions) *Handler {
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Limiter == nil {
		options.Limiter = platform.NewRateLimiter(5, 15*time.Minute)
	}
	return &Handler{
		repo:     repo,
		sessions: sessions,
		logger:   options.Logger,
		limiter:  options.Limiter,
		now:      options.Now,
		options:  options,
	}
}

// RegisterRoutes mounts the auth API. Overlapping paths are allowed to use
// different middleware without a framework.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/auth/register", platform.Chain(
		http.HandlerFunc(h.handleRegister),
		OriginGuard(h.options.AllowedOrigins),
	))
	mux.Handle("POST /api/v1/auth/login", platform.Chain(
		http.HandlerFunc(h.handleLogin),
		OriginGuard(h.options.AllowedOrigins),
	))
	mux.Handle("POST /api/v1/auth/logout", platform.Chain(
		http.HandlerFunc(h.handleLogout),
		OriginGuard(h.options.AllowedOrigins),
		LoadSession(h.sessions),
		CSRFProtect(),
	))
	mux.Handle("GET /api/v1/auth/me", platform.Chain(
		http.HandlerFunc(h.handleMe),
		RequireAuth(h.sessions),
	))
}

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var request registerRequest
	if !h.decode(w, r, &request) {
		return
	}
	email, err := NormalizeEmail(request.Email)
	if err != nil {
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "validation_error", "Некорректный email")
		return
	}
	if err := ValidatePassword(request.Password); err != nil {
		platform.WriteError(w, r, http.StatusUnprocessableEntity, "validation_error", "Пароль должен содержать от 12 до 128 символов")
		return
	}

	ip := clientIP(r)
	key := rateKey(ip, email)
	if allowed, retryAfter := h.limiter.Allow(key); !allowed {
		h.writeRateLimited(w, r, retryAfter)
		return
	}

	passwordHash, err := HashPassword(request.Password)
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	id, err := NewID()
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	user := User{
		ID:           id,
		Email:        email,
		PasswordHash: passwordHash,
		Role:         RoleGuest,
		CreatedAt:    h.now().UTC(),
	}
	if err := h.repo.CreateUser(r.Context(), user); err != nil {
		if errors.Is(err, ErrEmailTaken) {
			platform.WriteError(w, r, http.StatusConflict, "email_taken", "Этот email уже зарегистрирован")
			return
		}
		h.internalError(w, r, err)
		return
	}

	// Prevent session fixation: a session presented before registration is
	// never promoted to the new identity.
	h.revokeCurrentSession(r)

	session, token, csrf, err := h.sessions.Create(r.Context(), user.ID, ip, truncateString(r.UserAgent(), 512))
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.limiter.Reset(key)
	h.audit(r.Context(), &user.ID, "auth.register", "user", &user.ID, ip)
	h.setSessionCookies(w, token, csrf, session.ExpiresAt)
	platform.WriteJSON(w, http.StatusCreated, AuthResponse{User: user.Public(), CSRFToken: csrf})
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if !h.decode(w, r, &request) {
		return
	}

	ip := clientIP(r)
	email, emailErr := NormalizeEmail(request.Email)
	rateEmail := email
	if emailErr != nil {
		rateEmail = strings.ToLower(strings.TrimSpace(request.Email))
	}
	key := rateKey(ip, rateEmail)
	if allowed, retryAfter := h.limiter.Allow(key); !allowed {
		h.writeRateLimited(w, r, retryAfter)
		return
	}

	// Login accepts any existing password up to the registration maximum. The
	// error message is identical for every failure to avoid user enumeration.
	if emailErr != nil || request.Password == "" || utf8.RuneCountInString(request.Password) > 128 {
		h.audit(r.Context(), nil, "auth.login_failed", "user", nil, ip)
		h.writeInvalidCredentials(w, r)
		return
	}

	user, err := h.repo.UserByEmail(r.Context(), email)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			// Spend comparable time on unknown accounts so response timing does
			// not reveal which emails are registered.
			_, _ = VerifyPassword(request.Password, dummyHash())
			h.audit(r.Context(), nil, "auth.login_failed", "user", nil, ip)
			h.writeInvalidCredentials(w, r)
			return
		}
		h.internalError(w, r, err)
		return
	}

	valid, err := VerifyPassword(request.Password, user.PasswordHash)
	if err != nil || !valid || user.Disabled() {
		h.audit(r.Context(), nil, "auth.login_failed", "user", &user.ID, ip)
		h.writeInvalidCredentials(w, r)
		return
	}

	h.revokeCurrentSession(r)

	session, token, csrf, err := h.sessions.Create(r.Context(), user.ID, ip, truncateString(r.UserAgent(), 512))
	if err != nil {
		h.internalError(w, r, err)
		return
	}
	h.limiter.Reset(key)
	h.audit(r.Context(), &user.ID, "auth.login", "user", &user.ID, ip)
	h.setSessionCookies(w, token, csrf, session.ExpiresAt)
	platform.WriteJSON(w, http.StatusOK, AuthResponse{User: user.Public(), CSRFToken: csrf})
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if ok {
		if err := h.sessions.Revoke(r.Context(), session.ID); err != nil {
			h.internalError(w, r, err)
			return
		}
		h.audit(r.Context(), &session.UserID, "auth.logout", "user", &session.UserID, clientIP(r))
	}
	h.clearSessionCookies(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		platform.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход")
		return
	}
	session, _ := SessionFromContext(r.Context())
	response := AuthResponse{User: user.Public()}
	// The plaintext CSRF token is never stored server-side, so return it from
	// the double-submit cookie when it matches this session.
	if cookie, err := r.Cookie(CSRFCookieName); err == nil && CSRFMatches(session, cookie.Value) {
		response.CSRFToken = cookie.Value
	}
	platform.WriteJSON(w, http.StatusOK, response)
}

func (h *Handler) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := platform.DecodeJSON(r, dst)
	switch {
	case err == nil:
		return true
	case errors.Is(err, platform.ErrBodyTooLarge):
		platform.WriteError(w, r, http.StatusRequestEntityTooLarge, "request_too_large", "Тело запроса слишком велико")
	case errors.Is(err, platform.ErrUnsupportedMediaType):
		platform.WriteError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Ожидается application/json")
	default:
		platform.WriteError(w, r, http.StatusBadRequest, "invalid_json", "Некорректный JSON")
	}
	return false
}

func (h *Handler) writeInvalidCredentials(w http.ResponseWriter, r *http.Request) {
	platform.WriteError(w, r, http.StatusUnauthorized, "invalid_credentials", "Неверный email или пароль")
}

func (h *Handler) writeRateLimited(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	seconds := int(math.Ceil(retryAfter.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	platform.WriteError(w, r, http.StatusTooManyRequests, "rate_limited", "Слишком много попыток, попробуйте позже")
}

func (h *Handler) internalError(w http.ResponseWriter, r *http.Request, err error) {
	h.logger.Error("auth_request_failed",
		"request_id", platform.RequestIDFromContext(r.Context()),
		"path", r.URL.Path,
		"error", err,
	)
	platform.WriteError(w, r, http.StatusInternalServerError, "internal_error", "Внутренняя ошибка")
}

func (h *Handler) setSessionCookies(w http.ResponseWriter, token, csrf string, expires time.Time) {
	maxAge := int(h.sessions.TTL().Seconds())
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  expires.UTC(),
		HttpOnly: true,
		Secure:   h.options.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    csrf,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  expires.UTC(),
		HttpOnly: false, // read by the client for the X-CSRF-Token header
		Secure:   h.options.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) clearSessionCookies(w http.ResponseWriter) {
	expired := time.Unix(1, 0).UTC()
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  expired,
			HttpOnly: name == SessionCookieName,
			Secure:   h.options.CookieSecure,
			SameSite: http.SameSiteStrictMode,
		})
	}
}

func (h *Handler) revokeCurrentSession(r *http.Request) {
	session, _, err := h.sessions.SessionFromRequest(r.Context(), r)
	if err != nil {
		return
	}
	if err := h.sessions.Revoke(r.Context(), session.ID); err != nil {
		h.logger.Error("revoke_previous_session_failed",
			"request_id", platform.RequestIDFromContext(r.Context()),
			"error", err,
		)
	}
}

func (h *Handler) audit(ctx context.Context, actorID *string, action, entity string, entityID *string, ip string) {
	var ipPtr *string
	if ip != "" {
		value := ip
		ipPtr = &value
	}
	entry := AuditEntry{
		ActorID:   actorID,
		Action:    action,
		Entity:    entity,
		EntityID:  entityID,
		IP:        ipPtr,
		CreatedAt: h.now().UTC(),
	}
	if err := h.repo.AppendAudit(ctx, entry); err != nil {
		h.logger.Error("audit_append_failed",
			"request_id", platform.RequestIDFromContext(ctx),
			"action", action,
			"error", err,
		)
	}
}

// NormalizeEmail trims and lowercases an email and validates its shape. The
// database stores only normalised values, so lookups are case-insensitive.
func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > 254 {
		return "", errors.New("email must be 1..254 characters")
	}
	for _, r := range email {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("email contains control characters")
		}
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return "", errors.New("invalid email")
	}
	return email, nil
}

// ValidatePassword enforces the registration password length: 12..128
// characters, counted as Unicode code points.
func ValidatePassword(password string) error {
	length := utf8.RuneCountInString(password)
	if length < 12 || length > 128 {
		return fmt.Errorf("password must be 12..128 characters, got %d", length)
	}
	return nil
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Do not forward arbitrary text into the inet column or the rate-limit
	// key; malformed addresses become NULL/empty.
	if net.ParseIP(host) == nil {
		return ""
	}
	return host
}

func rateKey(ip, email string) string {
	return ip + "|" + email
}

func truncateString(value string, maxRunes int) string {
	if utf8.RuneCountInString(value) <= maxRunes {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxRunes])
}

// dummyHash is a valid Argon2id hash of a fixed, non-secret value. It is only
// used to equalise login timing for unknown accounts.
var dummyHash = sync.OnceValue(func() string {
	hash, err := HashPassword("timing-equalisation-dummy-password")
	if err != nil {
		return ""
	}
	return hash
})
