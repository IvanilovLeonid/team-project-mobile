# Приёмка Role A: платформа и авторизация

Среда: `docker compose up --build` или локальный PostgreSQL 16 + `go run ./cmd/api serve`. Только синтетические аккаунты. Для локального HTTP `COOKIE_SECURE=false`; для release — TLS и `COOKIE_SECURE=true`.

| № | Шаг | Ожидаемый результат | Автотест | Вручную |
|---|---|---|---|---|
| A1 | Зарегистрировать `guest@example.org` с паролем 12–128 символов | `201`, роль `guest`, выставлены `sid` и `csrf`; `sid` — `HttpOnly; SameSite=Strict` | `TestRegisterCreatesGuestAndSetsCookies`, `TestRegisterPasswordBoundaries` | не выполнено |
| A2 | Повторить регистрацию того же email | `409 email_taken`, второй пользователь не создан | `TestRegisterDuplicateEmail` | не выполнено |
| A3 | Войти с неверным паролем и с неизвестным email | Одинаковый `401 invalid_credentials`, cookie не выставляется | `TestLoginInvalidCredentialsAreGeneric` | не выполнено |
| A4 | Сделать 5 неудачных входов и шестой | Шестой — `429 rate_limited` с `Retry-After` | `TestLoginRateLimited` | не выполнено |
| A5 | Войти с валидным паролем | `200`, новая сессия; предыдущая сессия отозвана | `TestLoginSuccessAndSessionRotation` | не выполнено |
| A6 | Вызвать `POST /logout` без `X-CSRF-Token` / с неверным | `403 csrf_failed`, сессия не отозвана | `TestLogoutRequiresCSRFAndRevokes` | не выполнено |
| A7 | Вызвать `POST /logout` с токеном, затем повторить `me` со старым `sid` | `204`, cookie очищены; повторный `me` — `401` | `TestLogoutRequiresCSRFAndRevokes` | не выполнено |
| A8 | `GET /me` без сессии и с валидной сессией | `401`, затем `200` с `{id,email,role}` и CSRF-токеном | `TestMeReturnsUserAndCSRF` | не выполнено |
| A9 | Проверить тестовый admin-маршрут гостем и админом | Гость — `403`, админ — `200`, без сессии — `401` | `TestRequireRole` | не выполнено |
| A10 | Отправить `Origin: https://evil.example` на login/register | `403 origin_forbidden` | `TestOriginAllowList` | не выполнено |
| A11 | Отправить тело больше 1 MiB и неизвестные JSON-поля | `413` / `400`, пользователь не создан | `TestHandlerBodyLimit`, `TestRegisterRejectsUnknownFields` | не выполнено |
| A12 | Проверить `healthz` и `readyz` при доступной/недоступной БД | `200` / `503` без утечки DSN | `TestReadinessHandler`, `TestHealthHandler` | не выполнено |
| A13 | Запустить миграции дважды | Второй запуск не применяет файлы повторно | `TestSplitStatements`, `TestPostgresRepository` (integration, нужен PostgreSQL) | не выполнено |

## Ручной прогон через curl

```bash
BASE=http://localhost:8080
curl -i -c /tmp/cookies.txt -H 'Content-Type: application/json' \
  -d '{"email":"guest@example.org","password":"correct horse battery staple"}' \
  "$BASE/api/v1/auth/register"
curl -i -b /tmp/cookies.txt "$BASE/api/v1/auth/me"
```

Для logout возьмите значение cookie `csrf` и передайте его в `X-CSRF-Token`.

## Ограничения этой приёмки

- Реальный PostgreSQL не запускался в среде разработки: интеграционный тест компилируется и пропускается без `TEST_DATABASE_URL`.
- Docker-образ не собирался без Docker.
- `govulncheck` на Go 1.26.12 показывает 0 достижимых уязвимостей; 19 записей относятся к неиспользуемым путям модулей.
