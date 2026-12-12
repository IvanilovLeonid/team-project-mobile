# API авторизации и бронирования

Серверная часть с регистрацией, входом, серверными сессиями, CSRF, rate limit и RBAC. Сервер также обслуживает поиск номеров, создание, просмотр и отмену своих броней. См. [OpenAPI](../../api/openapi.yaml) и [проверки бронирования](../../docs/acceptance.md).

## Быстрый запуск через Docker Compose

Требования: Docker с Compose, свободные порты 8080 и 5432.

```bash
docker compose up --build
```

API: `http://localhost:8080`, PostgreSQL: `localhost:5432` (локальный синтетический пароль из `docker-compose.yml`). Миграции применяются при старте API. Локальный режим работает по HTTP с `COOKIE_SECURE=false`; для production нужен TLS и `COOKIE_SECURE=true`.

## Переменные окружения

| Переменная | Обязательна | По умолчанию | Назначение |
|---|---|---|---|
| `DATABASE_URL` | да | — | PostgreSQL DSN |
| `ADDR` | нет | `:8080` | Адрес HTTP-сервера |
| `SESSION_TTL` | нет | `168h` | Абсолютный срок жизни сессии |
| `COOKIE_SECURE` | нет | `true` | `Secure` у cookie; `false` только для локального HTTP |
| `ALLOWED_ORIGINS` | при `COOKIE_SECURE=true` | — | Список origin через запятую |

Шаблон `.env.example` (скопируйте в `.env` и замените значения):

```dotenv
ADDR=:8080
DATABASE_URL=postgres://hotel:CHANGE_ME@localhost:5432/hotel?sslmode=disable
SESSION_TTL=168h
# Local HTTP demo. In production use TLS and COOKIE_SECURE=true.
COOKIE_SECURE=false
ALLOWED_ORIGINS=http://localhost:8080
```

## Запуск без Docker

Нужны Go 1.26.12+ и PostgreSQL 16.

```bash
export DATABASE_URL='postgres://hotel:CHANGE_ME@localhost:5432/hotel?sslmode=disable'
export COOKIE_SECURE=false
export ALLOWED_ORIGINS=http://localhost:8080

go run ./cmd/api migrate
go run ./cmd/api admin create --email admin@example.org   # пароль вводится в stdin
go run ./cmd/api serve
```

`admin create` не принимает пароль из argv или env; терминал не скрывает ввод — это известное ограничение.

## API

| Метод | Путь | Доступ |
|---|---|---|
| `GET` | `/healthz` | публичный |
| `GET` | `/readyz` | публичный, проверяет PostgreSQL |
| `POST` | `/api/v1/auth/register` | публичный |
| `POST` | `/api/v1/auth/login` | публичный |
| `POST` | `/api/v1/auth/logout` | сессия + `X-CSRF-Token` |
| `GET` | `/api/v1/auth/me` | сессия |
| `GET` | `/api/v1/rooms` | публичный |
| `GET` | `/api/v1/bookings` | сессия, только свои брони |
| `POST` | `/api/v1/bookings` | сессия + `X-CSRF-Token` + `Idempotency-Key` |
| `POST` | `/api/v1/bookings/{id}/cancel` | владелец + `X-CSRF-Token` |

Ошибки: `{"code","message","request_id"}`. Cookie `sid` — `HttpOnly; SameSite=Strict`; cookie `csrf` читается клиентом и отправляется в `X-CSRF-Token` для изменяющих запросов с сессией.

## Проверки

Полный smoke-прогон с Docker (запускать в обычном терминале, не в песочнице Claude):

```bash
bash scripts/verify-role-a.sh
```

Скрипт поднимает compose, проверяет health/ready, регистрацию, `me`, CSRF, logout, rate limit, таблицы БД, тесты и интеграцию с PostgreSQL. Стек остаётся запущенным; остановка — `docker compose down`.

```bash
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./cmd/api
go test -count=1 ./engine

# Только при наличии PostgreSQL:
TEST_DATABASE_URL='postgres://hotel:CHANGE_ME@localhost:5432/hotel?sslmode=disable' \
  go test -tags integration ./internal/auth ./internal/booking
```

Без `TEST_DATABASE_URL`/`DATABASE_URL` интеграционный тест пропускается. OpenAPI: `api/openapi.yaml`. Модель угроз: `docs/threat-model.md`.

## Границы

- Нет booking-домена, админ-CRUD, клиента и Android-настроек — это зоны B и C.
- Локальный compose не терминирует TLS; production обязан использовать TLS-прокси.
- Rate limit хранится в памяти одного экземпляра.
- WebView хранит сессионную cookie в cookie jar, а не в Android Keystore; отклонение и остаточные риски описаны в threat model.
