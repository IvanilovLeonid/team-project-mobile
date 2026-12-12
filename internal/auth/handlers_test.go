package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hotel/mobile/internal/platform"
)

func TestRegisterCreatesGuestAndSetsCookies(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	rec := env.register(t, " Guest@Example.ORG ", testPassword, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := authBody(t, rec)
	if body.User.Email != "guest@example.org" {
		t.Errorf("email = %q, want normalised lower-case", body.User.Email)
	}
	if body.User.Role != RoleGuest {
		t.Errorf("role = %q, want %q", body.User.Role, RoleGuest)
	}
	if body.CSRFToken == "" {
		t.Error("response has no csrf_token")
	}

	sid, csrf := mustAuthCookies(t, rec)
	if !sid.HttpOnly {
		t.Error("sid cookie must be HttpOnly")
	}
	if sid.Secure {
		t.Error("sid cookie must not be Secure when COOKIE_SECURE=false")
	}
	if sid.SameSite != http.SameSiteStrictMode {
		t.Errorf("sid SameSite = %v, want Strict", sid.SameSite)
	}
	if sid.Path != "/" {
		t.Errorf("sid Path = %q, want /", sid.Path)
	}
	if sid.MaxAge != int(env.sessions.TTL().Seconds()) {
		t.Errorf("sid MaxAge = %d, want %d", sid.MaxAge, int(env.sessions.TTL().Seconds()))
	}
	if csrf.HttpOnly {
		t.Error("csrf cookie must be readable by the client (not HttpOnly)")
	}
	if csrf.SameSite != http.SameSiteStrictMode || csrf.Path != "/" {
		t.Errorf("csrf cookie attributes = %v/%q", csrf.SameSite, csrf.Path)
	}
	if body.CSRFToken != csrf.Value {
		t.Error("csrf_token body does not match the csrf cookie")
	}

	stored, err := env.repo.UserByEmail(context.Background(), "guest@example.org")
	if err != nil {
		t.Fatalf("UserByEmail: %v", err)
	}
	if stored.Role != RoleGuest {
		t.Errorf("stored role = %q, want guest", stored.Role)
	}
	if stored.PasswordHash == "" || stored.PasswordHash == testPassword {
		t.Error("password was not hashed before storage")
	}
}

func TestCookieSecureFlag(t *testing.T) {
	env := newTestEnv(t, envOptions{cookieSecure: true})
	rec := env.register(t, "secure@example.org", testPassword, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d", rec.Code)
	}
	sid, csrf := mustAuthCookies(t, rec)
	if !sid.Secure || !csrf.Secure {
		t.Errorf("Secure flags: sid=%v csrf=%v, want true", sid.Secure, csrf.Secure)
	}
}

func TestRegisterPasswordBoundaries(t *testing.T) {
	tests := []struct {
		length int
		status int
		code   string
	}{
		{11, http.StatusUnprocessableEntity, "validation_error"},
		{12, http.StatusCreated, ""},
		{128, http.StatusCreated, ""},
		{129, http.StatusUnprocessableEntity, "validation_error"},
	}
	for _, tc := range tests {
		t.Run(strconv.Itoa(tc.length), func(t *testing.T) {
			env := newTestEnv(t, envOptions{})
			email := "boundary" + strconv.Itoa(tc.length) + "@example.org"
			rec := env.register(t, email, longPassword(tc.length), nil)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.code != "" && errorCode(t, rec) != tc.code {
				t.Fatalf("code = %q, want %q", errorCode(t, rec), tc.code)
			}
		})
	}
}

func TestRegisterDuplicateEmail(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.seedUser(t, "dup@example.org", RoleGuest)
	rec := env.register(t, "DUP@example.org", testPassword, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "email_taken" {
		t.Fatalf("code = %q, want email_taken", code)
	}
}

func TestRegisterRejectsUnknownFields(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	rec := env.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "role@example.org", "password": testPassword, "role": "admin",
	}, nil, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if _, err := env.repo.UserByEmail(context.Background(), "role@example.org"); err == nil {
		t.Fatal("a request with an injected role created a user")
	}
}

func TestLoginInvalidCredentialsAreGeneric(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.seedUser(t, "user@example.org", RoleGuest)

	wrongPassword := env.login(t, "user@example.org", "definitely-wrong", nil, nil)
	unknownUser := env.login(t, "nobody@example.org", testPassword, nil, nil)

	if wrongPassword.Code != http.StatusUnauthorized || unknownUser.Code != http.StatusUnauthorized {
		t.Fatalf("statuses = %d/%d, want 401/401", wrongPassword.Code, unknownUser.Code)
	}
	var first, second platform.ErrorBody
	if err := json.Unmarshal(wrongPassword.Body.Bytes(), &first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if err := json.Unmarshal(unknownUser.Body.Bytes(), &second); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if first.Code != second.Code || first.Message != second.Message {
		t.Fatalf("responses differ: %+v vs %+v", first, second)
	}
	if first.Code != "invalid_credentials" {
		t.Errorf("code = %q, want invalid_credentials", first.Code)
	}
}

func TestLoginRateLimited(t *testing.T) {
	limiter := platform.NewRateLimiter(5, 15*time.Minute)
	env := newTestEnv(t, envOptions{limiter: limiter})
	env.seedUser(t, "user@example.org", RoleGuest)

	for i := 0; i < 5; i++ {
		rec := env.login(t, "user@example.org", "wrong-password", nil, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d status = %d, want 401", i+1, rec.Code)
		}
	}
	rec := env.login(t, "user@example.org", "wrong-password", nil, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: %s", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "rate_limited" {
		t.Errorf("code = %q, want rate_limited", code)
	}
	retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || retry < 1 || retry > 900 {
		t.Errorf("Retry-After = %q, want 1..900 seconds", rec.Header().Get("Retry-After"))
	}
}

func TestLoginSuccessAndSessionRotation(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.seedUser(t, "user@example.org", RoleGuest)

	registerRec := env.register(t, "user@example.org", testPassword, nil)
	if registerRec.Code != http.StatusConflict {
		// The user was seeded directly, so registration must conflict.
		t.Fatalf("seed registration status = %d", registerRec.Code)
	}

	first := env.login(t, "user@example.org", testPassword, nil, nil)
	if first.Code != http.StatusOK {
		t.Fatalf("login status = %d: %s", first.Code, first.Body.String())
	}
	sid1, _ := mustAuthCookies(t, first)
	if body := authBody(t, first); body.User.Email != "user@example.org" {
		t.Errorf("login user = %q", body.User.Email)
	}

	second := env.login(t, "USER@example.org", testPassword, []*http.Cookie{sid1}, nil)
	if second.Code != http.StatusOK {
		t.Fatalf("second login status = %d", second.Code)
	}
	sid2, _ := mustAuthCookies(t, second)
	if sid1.Value == sid2.Value {
		t.Fatal("login did not rotate the session token")
	}
	oldSession, ok := env.repo.sessionByToken(sid1.Value)
	if !ok {
		t.Fatal("first session not found")
	}
	if !oldSession.Revoked() {
		t.Fatal("session presented at login was not revoked (session fixation)")
	}
}

func TestMeReturnsUserAndCSRF(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	rec := env.register(t, "me@example.org", testPassword, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rec.Code)
	}
	sid, csrf := mustAuthCookies(t, rec)

	me := env.do(t, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{sid, csrf}, nil)
	if me.Code != http.StatusOK {
		t.Fatalf("me status = %d: %s", me.Code, me.Body.String())
	}
	body := authBody(t, me)
	if body.User.Email != "me@example.org" || body.User.Role != RoleGuest {
		t.Errorf("me user = %+v", body.User)
	}
	if body.CSRFToken != csrf.Value {
		t.Errorf("me csrf_token = %q, want the csrf cookie value", body.CSRFToken)
	}

	withoutCSRF := env.do(t, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{sid}, nil)
	if withoutCSRF.Code != http.StatusOK {
		t.Fatalf("me without csrf status = %d", withoutCSRF.Code)
	}
	if got := authBody(t, withoutCSRF).CSRFToken; got != "" {
		t.Errorf("csrf_token = %q, want empty when the cookie is absent", got)
	}

	anonymous := env.do(t, http.MethodGet, "/api/v1/auth/me", nil, nil, nil)
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous me status = %d, want 401", anonymous.Code)
	}
	if code := errorCode(t, anonymous); code != "unauthorized" {
		t.Errorf("anonymous code = %q", code)
	}
}

func TestLogoutRequiresCSRFAndRevokes(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	rec := env.register(t, "logout@example.org", testPassword, nil)
	sid, csrf := mustAuthCookies(t, rec)

	withoutToken := env.do(t, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{sid}, nil)
	if withoutToken.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF status = %d, want 403", withoutToken.Code)
	}
	if code := errorCode(t, withoutToken); code != "csrf_failed" {
		t.Errorf("code = %q, want csrf_failed", code)
	}

	withWrongToken := env.do(t, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{sid},
		map[string]string{platform.HeaderCSRF: "wrong-token"})
	if withWrongToken.Code != http.StatusForbidden {
		t.Fatalf("logout with wrong CSRF status = %d, want 403", withWrongToken.Code)
	}

	ok := env.do(t, http.MethodPost, "/api/v1/auth/logout", nil, []*http.Cookie{sid},
		map[string]string{platform.HeaderCSRF: csrf.Value})
	if ok.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d: %s", ok.Code, ok.Body.String())
	}
	cleared := responseCookies(t, ok)
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		cookie, found := cleared[name]
		if !found || cookie.MaxAge != -1 {
			t.Errorf("%s cookie was not cleared: %+v", name, cookie)
		}
	}

	session, found := env.repo.sessionByToken(sid.Value)
	if !found {
		t.Fatal("session not found after logout")
	}
	if !session.Revoked() {
		t.Fatal("session was not revoked")
	}

	me := env.do(t, http.MethodGet, "/api/v1/auth/me", nil, []*http.Cookie{sid}, nil)
	if me.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401", me.Code)
	}

	// Logout is idempotent even without any session cookie.
	again := env.do(t, http.MethodPost, "/api/v1/auth/logout", nil, nil, nil)
	if again.Code != http.StatusNoContent {
		t.Fatalf("second logout status = %d, want 204", again.Code)
	}

	actions := strings.Join(env.repo.auditActions(), ",")
	for _, want := range []string{"auth.register", "auth.logout"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit actions %q do not contain %q", actions, want)
		}
	}
}

func TestOriginAllowList(t *testing.T) {
	env := newTestEnv(t, envOptions{})

	blocked := env.register(t, "origin@example.org", testPassword,
		map[string]string{"Origin": "https://evil.example"})
	if blocked.Code != http.StatusForbidden {
		t.Fatalf("bad origin status = %d, want 403", blocked.Code)
	}
	if code := errorCode(t, blocked); code != "origin_forbidden" {
		t.Errorf("code = %q", code)
	}

	allowed := env.register(t, "origin@example.org", testPassword,
		map[string]string{"Origin": "https://app.example"})
	if allowed.Code != http.StatusCreated {
		t.Fatalf("allowed origin status = %d: %s", allowed.Code, allowed.Body.String())
	}

	noOrigin := env.register(t, "no-origin@example.org", testPassword, nil)
	if noOrigin.Code != http.StatusCreated {
		t.Fatalf("no origin status = %d: %s", noOrigin.Code, noOrigin.Body.String())
	}
}

func TestDisabledUserCannotLogin(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.seedUser(t, "blocked@example.org", RoleGuest)
	env.repo.setDisabled("blocked@example.org", env.now)

	rec := env.login(t, "blocked@example.org", testPassword, nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if code := errorCode(t, rec); code != "invalid_credentials" {
		t.Errorf("code = %q, want invalid_credentials", code)
	}
}

func TestLoginNormalizesEmail(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.seedUser(t, "user@example.org", RoleGuest)
	rec := env.login(t, "  USER@Example.ORG ", testPassword, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandlerBodyLimit(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	rec := env.do(t, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":    strings.Repeat("a", int(platform.DefaultBodyLimit)),
		"password": testPassword,
	}, nil, nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if code := errorCode(t, rec); code != "request_too_large" {
		t.Errorf("code = %q, want request_too_large", code)
	}
}

func TestRegisterRevokesPresentedSession(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	first := env.register(t, "first@example.org", testPassword, nil)
	sid, _ := mustAuthCookies(t, first)
	second := env.register(t, "second@example.org", testPassword, map[string]string{
		"Cookie": SessionCookieName + "=" + sid.Value,
	})
	if second.Code != http.StatusCreated {
		t.Fatalf("second register status = %d: %s", second.Code, second.Body.String())
	}
	session, found := env.repo.sessionByToken(sid.Value)
	if !found || !session.Revoked() {
		t.Fatal("session presented at registration was not revoked")
	}
}

func TestRegistrationAuditFailureDoesNotFailRequest(t *testing.T) {
	env := newTestEnv(t, envOptions{})
	env.repo.auditErr = context.DeadlineExceeded
	rec := env.register(t, "audit@example.org", testPassword, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 despite an audit failure", rec.Code)
	}
}
