# Приёмка Role A: платформа и авторизация

Среда: `docker compose up --build` или локальный PostgreSQL 16 + `go run ./cmd/api serve`. Только синтетические аккаунты. Для локального HTTP `COOKIE_SECURE=false`; для release — TLS и `COOKIE_SECURE=true`.

| № | Шаг | Ожидаемый результат | Автотест | Вручную |
|---|---|---|---|---|
| A1 | Зарегистрировать `guest@example.org` с паролем 12–128 символов | `201`, роль `guest`, выставлены `sid` и `csrf`; `sid` — `HttpOnly; SameSite=Strict` | `TestRegisterCreatesGuestAndSetsCookies`, `TestRegisterPasswordBoundaries` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A2 | Повторить регистрацию того же email | `409 email_taken`, второй пользователь не создан | `TestRegisterDuplicateEmail` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A3 | Войти с неверным паролем и с неизвестным email | Одинаковый `401 invalid_credentials`, cookie не выставляется | `TestLoginInvalidCredentialsAreGeneric` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A4 | Сделать 5 неудачных входов и шестой | Шестой — `429 rate_limited` с `Retry-After` | `TestLoginRateLimited` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A5 | Войти с валидным паролем | `200`, новая сессия; предыдущая сессия отозвана | `TestLoginSuccessAndSessionRotation` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A6 | Вызвать `POST /logout` без `X-CSRF-Token` / с неверным | `403 csrf_failed`, сессия не отозвана | `TestLogoutRequiresCSRFAndRevokes` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A7 | Вызвать `POST /logout` с токеном, затем повторить `me` со старым `sid` | `204`, cookie очищены; повторный `me` — `401` | `TestLogoutRequiresCSRFAndRevokes` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A8 | `GET /me` без сессии и с валидной сессией | `401`, затем `200` с `{id,email,role}` и CSRF-токеном | `TestMeReturnsUserAndCSRF` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A9 | Проверить тестовый admin-маршрут гостем и админом | Гость — `403`, админ — `200`, без сессии — `401` | `TestRequireRole` | автотест; HTTP-admin-маршрута в Role A нет |
| A10 | Отправить `Origin: https://evil.example` на login/register | `403 origin_forbidden` | `TestOriginAllowList` | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |
| A11 | Отправить тело больше 1 MiB и неизвестные JSON-поля | `413` / `400`, пользователь не создан | `TestHandlerBodyLimit`, `TestRegisterRejectsUnknownFields` | частично: неизвестное поле `400` вручную; `413` — автотест |
| A12 | Проверить `healthz` и `readyz` при доступной/недоступной БД | `200` / `503` без утечки DSN | `TestReadinessHandler`, `TestHealthHandler` | частично: `200` вручную; `503` — автотест |
| A13 | Запустить миграции дважды | Второй запуск не применяет файлы повторно | `TestSplitStatements`, `TestPostgresRepository` (integration, нужен PostgreSQL) | выполнено 12.12.2026 (Docker Desktop + PostgreSQL 16) |

## Ручной прогон через curl

```bash
BASE=http://localhost:8080
curl -i -c /tmp/cookies.txt -H 'Content-Type: application/json' \
  -d '{"email":"guest@example.org","password":"correct horse battery staple"}' \
  "$BASE/api/v1/auth/register"
curl -i -b /tmp/cookies.txt "$BASE/api/v1/auth/me"
```

Для logout возьмите значение cookie `csrf` и передайте его в `X-CSRF-Token`.

## Результат прогона 12.12.2026

- Docker Desktop + PostgreSQL 16: `docker compose up --build`, `healthz`/`readyz`, регистрация, дубликат email, `me`, logout с CSRF и без, rate limit, `Origin: https://evil.example`, неизвестное JSON-поле и ротация сессии проверены вручную.
- `TestPostgresRepository` с реальным PostgreSQL — PASS; повторный запуск миграций не применяет файлы заново.
- `go test -race ./...`, `go vet ./...`, `go build ./cmd/api`, `go test ./engine` — PASS.
- `govulncheck` на Go 1.26.12 — 0 достижимых уязвимостей; 19 записей относятся к неиспользуемым путям модулей.
- Не покрыто вручную: `503` при недоступной БД и `413` для тела > 1 MiB — проверяются юнит-тестами; RBAC admin — тестовым маршрутом, потому что HTTP-admin-маршрута в Role A нет.
