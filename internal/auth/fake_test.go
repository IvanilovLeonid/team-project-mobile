package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"hotel/mobile/internal/platform"
)

// fakeRepo is an in-memory Repository used by unit tests. It keeps the same
// semantics as Postgres for the cases the handlers rely on.
type fakeRepo struct {
	mu sync.Mutex

	usersByID    map[string]User
	userIDByMail map[string]string
	sessionByID  map[string]Session
	sessionBySum map[string]string
	audits       []AuditEntry

	createUserErr    error
	createSessionErr error
	sessionErr       error
	revokeErr        error
	auditErr         error
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		usersByID:    make(map[string]User),
		userIDByMail: make(map[string]string),
		sessionByID:  make(map[string]Session),
		sessionBySum: make(map[string]string),
	}
}

func (f *fakeRepo) CreateUser(ctx context.Context, user User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createUserErr != nil {
		return f.createUserErr
	}
	if _, ok := f.userIDByMail[user.Email]; ok {
		return ErrEmailTaken
	}
	f.usersByID[user.ID] = user
	f.userIDByMail[user.Email] = user.ID
	return nil
}

func (f *fakeRepo) UserByEmail(ctx context.Context, email string) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.userIDByMail[email]
	if !ok {
		return User{}, ErrNotFound
	}
	return f.usersByID[id], nil
}

func (f *fakeRepo) UserByID(ctx context.Context, id string) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.usersByID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return user, nil
}

func (f *fakeRepo) CreateSession(ctx context.Context, session Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createSessionErr != nil {
		return f.createSessionErr
	}
	f.sessionByID[session.ID] = session
	f.sessionBySum[string(session.TokenHash)] = session.ID
	return nil
}

func (f *fakeRepo) SessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sessionErr != nil {
		return Session{}, f.sessionErr
	}
	id, ok := f.sessionBySum[string(tokenHash)]
	if !ok {
		return Session{}, ErrNotFound
	}
	return f.sessionByID[id], nil
}

func (f *fakeRepo) RevokeSession(ctx context.Context, sessionID string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.revokeErr != nil {
		return f.revokeErr
	}
	session, ok := f.sessionByID[sessionID]
	if !ok || session.RevokedAt != nil {
		return nil
	}
	session.RevokedAt = &at
	f.sessionByID[sessionID] = session
	return nil
}

func (f *fakeRepo) RevokeUserSessions(ctx context.Context, userID string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, session := range f.sessionByID {
		if session.UserID == userID && session.RevokedAt == nil {
			session.RevokedAt = &at
			f.sessionByID[id] = session
		}
	}
	return nil
}

func (f *fakeRepo) AppendAudit(ctx context.Context, entry AuditEntry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.auditErr != nil {
		return f.auditErr
	}
	f.audits = append(f.audits, entry)
	return nil
}

func (f *fakeRepo) session(id string) (Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session, ok := f.sessionByID[id]
	return session, ok
}

func (f *fakeRepo) sessionByToken(token string) (Session, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.sessionBySum[string(HashToken(token))]
	if !ok {
		return Session{}, false
	}
	return f.sessionByID[id], true
}

func (f *fakeRepo) setDisabled(email string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.userIDByMail[email]
	if !ok {
		return
	}
	user := f.usersByID[id]
	user.DisabledAt = &at
	f.usersByID[id] = user
}

func (f *fakeRepo) auditActions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	actions := make([]string, 0, len(f.audits))
	for _, entry := range f.audits {
		actions = append(actions, entry.Action)
	}
	return actions
}

const testPassword = "correct horse battery staple"

var seededHash = sync.OnceValue(func() string {
	hash, err := HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return hash
})

type envOptions struct {
	limiter       *platform.RateLimiter
	cookieSecure  bool
	allowedOrigin []string
}

type testEnv struct {
	repo     *fakeRepo
	handler  http.Handler
	sessions *SessionService
	now      time.Time
}

func newTestEnv(t *testing.T, options envOptions) *testEnv {
	t.Helper()
	repo := newFakeRepo()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	env := &testEnv{repo: repo, now: now}
	clock := func() time.Time { return env.now }
	env.sessions = NewSessionService(repo, time.Hour, clock)
	if options.limiter == nil {
		options.limiter = platform.NewRateLimiter(1000, time.Minute)
	}
	if options.allowedOrigin == nil {
		options.allowedOrigin = []string{"https://app.example"}
	}
	handler := NewHandler(repo, env.sessions, HandlerOptions{
		CookieSecure:   options.cookieSecure,
		AllowedOrigins: options.allowedOrigin,
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Limiter:        options.limiter,
		Now:            clock,
	})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	env.handler = platform.Chain(
		mux,
		platform.RequestIDMiddleware,
		platform.BodyLimitMiddleware(platform.DefaultBodyLimit),
	)
	return env
}

func (e *testEnv) seedUser(t *testing.T, email, role string) User {
	t.Helper()
	id, err := NewID()
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	user := User{
		ID:           id,
		Email:        email,
		PasswordHash: seededHash(),
		Role:         role,
		CreatedAt:    e.now,
	}
	if err := e.repo.CreateUser(context.Background(), user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return user
}

func (e *testEnv) do(t *testing.T, method, path string, body any, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(encoded)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "203.0.113.7:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *testEnv) register(t *testing.T, email, password string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": email, "password": password,
	}, nil, headers)
}

func (e *testEnv) login(t *testing.T, email, password string, cookies []*http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": email, "password": password,
	}, cookies, headers)
}

func responseCookies(t *testing.T, rec *httptest.ResponseRecorder) map[string]*http.Cookie {
	t.Helper()
	cookies := make(map[string]*http.Cookie)
	for _, cookie := range rec.Result().Cookies() {
		cookies[cookie.Name] = cookie
	}
	return cookies
}

func mustAuthCookies(t *testing.T, rec *httptest.ResponseRecorder) (*http.Cookie, *http.Cookie) {
	t.Helper()
	cookies := responseCookies(t, rec)
	sid, ok := cookies[SessionCookieName]
	if !ok {
		t.Fatalf("response has no %s cookie: %v", SessionCookieName, cookies)
	}
	csrf, ok := cookies[CSRFCookieName]
	if !ok {
		t.Fatalf("response has no %s cookie: %v", CSRFCookieName, cookies)
	}
	return sid, csrf
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body platform.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body.Code
}

func authBody(t *testing.T, rec *httptest.ResponseRecorder) AuthResponse {
	t.Helper()
	var body AuthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode auth body %q: %v", rec.Body.String(), err)
	}
	return body
}

func jsonString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func longPassword(n int) string {
	return strings.Repeat("p", n)
}

func describe(body AuthResponse) string {
	return fmt.Sprintf("%s/%s", body.User.Email, body.User.Role)
}
