# Модель угроз: контур аутентификации «Лучшей»

Дата: 2026-12-12. Область: Role A — платформа, авторизация и безопасность
(`cmd/api`, `internal/platform`, `internal/auth`, `migrations/0001_auth.sql`).

Смежные зоны: Role B отвечает за домен бронирования и проверку владельца
ресурса; Role C — за Android-манифест, `INTERNET`, Network Security
Configuration, TLS-терминацию и клиентское хранилище. Эта модель фиксирует,
что делает Role A и какие риски остаются на стороне B, C и инфраструктуры.

Термины: **актив** — то, что защищаем; **граница доверия** — место перехода
данных между компонентами с разными привилегиями; **угроза** — актор +
действие + актив; **контроль** — проверяемый механизм; **остаточный риск** —
то, что осталось после контроля и осознанно принято.

## 1. Активы

| # | Актив | Почему важен | Где находится |
|---|---|---|---|
| A1 | Пароль в открытом виде | Компрометация аккаунта | Только память обработчика запроса; не логируется и не хранится |
| A2 | Хеши паролей | Офлайн-подбор после утечки БД | `users.password_hash` (Argon2id) |
| A3 | Сессионный токен `sid` | Полный доступ к аккаунту | Cookie клиента; в БД только `sessions.token_hash` (SHA-256) |
| A4 | CSRF-токен | Защита изменяющих запросов | Cookie `csrf` (не HttpOnly); в БД только `sessions.csrf_hash` |
| A5 | Email пользователя | Идентификатор входа; чувствительные данные | `users.email`, только синтетические адреса |
| A6 | Журнал аудита | Разбор инцидентов и неотказуемость | `audit_log` |
| A7 | Доступность auth API | Вход и продление сессии | Процесс API, PostgreSQL |
| A8 | База PostgreSQL | Пользователи, сессии, аудит | Контейнер/сервер БД |
| A9 | Конфигурация и секреты | `DATABASE_URL`, ключи развёртывания | Переменные окружения и secret store, не репозиторий |
| A10 | Цепочка сборки | Подмена бинарника или зависимости | `go.mod`, `go.sum`, `Dockerfile`, CI (C) |
| A11 | Cookie-хранилище WebView | Токен сессии на устройстве | Клиент (C); отклонение от Keystore описано ниже |
| A12 | Роли и права | Эскалация `guest` → `admin` | `users.role`, проверки `RequireRole` |

## 2. Границы доверия и поток данных

```text
Пользователь
   │ ввод email/пароля
   ▼
WebView / браузер (Role C)  ──HTTPS──▶  Go API (Role A)  ──SQL/TCP──▶  PostgreSQL
   │ cookie sid (HttpOnly)                 │ env: DATABASE_URL          │ users
   │ cookie csrf (читается JS)             │ stdout: JSON-логи          │ sessions
   │ никаких токенов в localStorage        │ in-memory rate limiter     │ audit_log
   ▼                                       ▼
Локальное хранилище клиента            Оператор / сборщик логов
```

| Граница | Что пересекает | Кто контролирует |
|---|---|---|
| B1: клиент ↔ API | Пароль, cookie, CSRF-заголовок, JSON | A (валидация, cookie, CSRF) + C (TLS, NSC) |
| B2: API ↔ PostgreSQL | Параметризованный SQL, хеши | A |
| B3: оператор ↔ конфигурация | `DATABASE_URL`, `COOKIE_SECURE`, `ALLOWED_ORIGINS` | A (чтение env) + инфраструктура (secret store) |
| B4: экземпляр API ↔ экземпляр API | Счётчики rate limit | A; счётчики не разделяются |
| B5: пакет приложения ↔ сеть | `INTERNET`, HTTPS | C |
| B6: API ↔ сборщик логов | Структурные строки без секретов | A |

Допущения: данные только синтетические; письма не отправляются; TLS
терминируется прокси/инфраструктурой (C), а `docker-compose.yml` поднимает
локальный HTTP для разработки.

## 3. Таблица угроз

| # | Актив | Граница | Угроза (актор, действие) | Контроль | Доказательство | MASVS | Остаточный риск |
|---|---|---|---|---|---|---|---|
| T1 | A1, A7 | B1 | Подбор пароля или credential stuffing по login/register | Лимит 5 попыток / 15 мин на IP+email, `429` + `Retry-After`, одинаковый `401` | `internal/platform/ratelimit.go`, `internal/auth/handlers.go`, `TestLoginRateLimited` | AUTH | Лимит в памяти одного экземпляра; при нескольких репликах эффективный лимит умножается. Ключ включает email, поэтому при переборе разных адресов нужен дополнительный лимит по IP на прокси |
| T2 | A2 | B2 | Офлайн-подбор после утечки БД | Argon2id m=64 MiB, t=3, p=2, соль 16 байт, ключ 32 байта; параметры ограничены при разборе | `internal/auth/password.go`, `TestHashPasswordAndVerify`, `TestVerifyPasswordRejectsMalformedHashes` | CRYPTO | Слабый пароль пользователя всё равно подбирается; парольная политика ограничена длиной |
| T3 | A3 | B1 | Кража сессии через XSS или чтение cookie из JS | `sid` — `HttpOnly`; CSP `default-src 'none'` на ответах API; токены не попадают в localStorage | `setSessionCookies` в `internal/auth/handlers.go`, `SecurityHeadersMiddleware` в `internal/platform/http.go`, `TestRegisterCreatesGuestAndSetsCookies` | AUTH, STORAGE | XSS в самом WebView или компрометация устройства/процесса обходят cookie-флаги |
| T4 | A3, A4 | B1 | CSRF: чужой сайт инициирует logout, login или иной POST | `SameSite=Strict`, double-submit `X-CSRF-Token` (сравнение хешей), проверка `Origin` по allow-list; при `COOKIE_SECURE=true` список обязателен | `internal/auth/middleware.go` (`CSRFProtect`, `OriginGuard`), `internal/platform/config.go`, `TestLogoutRequiresCSRFAndRevokes`, `TestOriginAllowList`, `TestLoadConfigRequiresOriginsWhenSecure` | AUTH | Login/register не имеют сессии и защищены `OriginGuard`, а не CSRF-токеном: не-браузерный клиент без `Origin` проходит, но он не является CSRF-вектором. Пустой список допустим только в явном локальном HTTP-режиме (`COOKIE_SECURE=false`) |
| T5 | A3 | B1 | Session fixation: злоумышленник навязывает известный `sid` | Ротация сессии при login/register; предъявленная сессия отзывается | `internal/auth/handlers.go`, `TestLoginSuccessAndSessionRotation`, `TestRegisterRevokesPresentedSession` | AUTH | Не выявлен |
| T6 | A12 | B1, B2 | Эскалация `guest` → `admin` через поле запроса | Роль берётся только из БД; `RequireRole` сравнивает роль; неизвестные JSON-поля запрещены | `internal/auth/handlers.go`, `internal/auth/middleware.go`, `TestRequireRole`, `TestRegisterRejectsUnknownFields` | AUTH | Администратор создаётся только CLI `api admin create`; процесс CLI имеет доступ к БД |
| T7 | A8 | B2 | SQL-инъекция | Только параметризованные запросы pgx; идентификаторы не конкатенируются | `internal/auth/repository.go`, `migrations/0001_auth.sql` | CODE | Не выявлен при ревью |
| T8 | A1, A5 | B6 | Пароли, токены или email попадают в логи | Логи пишут только `request_id`, метод, путь, статус, длительность; тело и заголовки не логируются | `internal/platform/http.go`, `TestLoggingMiddlewareDoesNotLogBody` | PRIVACY | Текст паники или ошибки БД теоретически может содержать данные; значения паники в этом коде не содержат секретов |
| T9 | A3, A4 | B1, B5 | Перехват трафика | TLS на инфраструктуре; `Secure` cookie и HSTS при `COOKIE_SECURE=true`; NSC и запрет cleartext — зона C | `internal/platform/http.go`, `Dockerfile`, `docker-compose.yml`; NSC в `app/` (C) | NETWORK | Локальный compose работает по HTTP с `COOKIE_SECURE=false`; это только для разработки |
| T10 | A7 | B1 | DoS большим или медленным запросом | Лимит тела 1 MiB, таймауты сервера, ограничение длины email/пароля | `internal/platform/http.go`, `cmd/api/main.go`, `TestBodyLimitAndDecodeJSON` | CODE | Нет глобального rate limit и защиты L3/L4; карта лимитера растёт с числом уникальных ключей в пределах окна; каждая проверка Argon2 занимает около 64 MiB; рекомендуется прокси/ingress и лимит конкурентности |
| T11 | A8, A9 | B3 | Утечка учётных данных БД через репозиторий | Секреты только в env; `.env*` в `.gitignore`; в compose только синтетический локальный пароль; значения по умолчанию не для production | `docker-compose.yml`, `Dockerfile`, `.gitignore` | STORAGE | Оператор обязан использовать secret store; локальный пароль по умолчанию не для production |
| T12 | A6 | B2, B6 | Отказ от действий или подмена аудита | Append-only `audit_log` с actor/action/entity/IP/временем; запись best-effort не ломает запрос | `migrations/0001_auth.sql`, `audit` в `internal/auth/handlers.go`, `TestRegistrationAuditFailureDoesNotFailRequest` | AUTH, PRIVACY | Администратор БД может изменить журнал; нет retention и WORM-хранилища |
| T13 | A3 | B1 | Повтор украденного токена после logout | Серверная проверка `revoked_at` и `expires_at`; отзыв при logout и ротации | `internal/auth/session.go`, `internal/auth/repository.go`, `TestLogoutRequiresCSRFAndRevokes` | AUTH | Украденный токен действует до отзыва или истечения TTL (по умолчанию 168 ч) |
| T14 | A10 | B2, B3 | Подмена зависимости или образа | Зафиксированы `go.mod`/`go.sum`; `pgx v5.9.2`, `x/text v0.41.0`, toolchain Go 1.26.12; pinned-образ в Dockerfile | `go.mod`, `go.sum`, `Dockerfile` | CODE | `govulncheck` на Go 1.26.12: 0 достижимых уязвимостей; 19 записей в неиспользуемых путях модулей. SBOM — задача CI (C) |
| T15 | A12 | B2 | Вход в отключённый аккаунт | `disabled_at` проверяется и при login, и при валидации сессии | `internal/auth/session.go`, `internal/auth/handlers.go`, `TestDisabledUserCannotLogin` | AUTH | Заблокированный пользователь сохраняет уже выданный токен до истечения TTL, если сессии не отозваны |
| T16 | A11 | B5 | Токен сессии хранится в WebView cookie jar, а не в Android Keystore | Отклонение зафиксировано: `HttpOnly`, `Secure`, `SameSite=Strict`, TTL, отзыв на сервере; токен не дублируется в localStorage | Этот документ; `setSessionCookies`; клиентская часть — C | AUTH, STORAGE | Cookie jar приложения не аппаратно защищён; при root/компрометации устройства токен может быть извлечён |

## 4. Остаточные риски и осознанные отклонения

1. **WebView cookie вместо Android Keystore.** Сессия хранится в cookie
   WebView, а не в Keystore. Компенсации: `HttpOnly`, `Secure` (при HTTPS),
   `SameSite=Strict`, ограниченный TTL, серверный отзыв, отсутствие токена в
   `localStorage`. Цена: cookie jar не привязан к аппаратному хранилищу и может
   быть извлечён на rooted-устройстве. Альтернатива — нативный клиент с
   Keystore; вне рамок этой версии.
2. **Rate limit только в памяти процесса.** Счётчики не разделяются между
   репликами, поэтому при N экземплярах эффективный лимит — примерно 5×N
   попыток. Для одного учебного инстанса приемлемо; для нескольких реплик нужен
   Redis/прокси. Решение задокументировано, а не скрыто.
3. **TLS не входит в compose.** Локальный стек работает по HTTP и выставляет
   `COOKIE_SECURE=false`. В production TLS терминируется прокси, а
   `COOKIE_SECURE=true` включает `Secure` cookie и HSTS.
4. **`ALLOWED_ORIGINS` необязателен.** Пустой список разрешает любой
   `Origin`; изменяющие запросы всё равно требуют CSRF-токен. Production должен
   задать конкретные origin.
5. **Пароль администратора вводится в stdin без скрытия ввода.** Пароль не
   передаётся в argv или env и не логируется, но при интерактивном вводе
   отображается в терминале. Для автоматизации можно подать пароль через pipe
   в stdin. Полное скрытие ввода потребовало бы `golang.org/x/term`, которая не
   входит в разрешённый набор зависимостей.
6. **Нет подтверждения email, MFA, восстановления пароля и блокировки
   аккаунта сверх rate limit.** Для учебного проекта с синтетическими данными
   это принято; отмечено как направление развития.
7. **Аудит не неизменяем.** `audit_log` защищён только правами БД; нет
   retention-политики, подписи и WORM-хранилища.
8. **Нет глобального rate limit и защиты от распределённого DoS.** Лимит тела
   1 MiB и таймауты сервера снижают риск, но ingress/прокси остаётся внешним
   контролем.
9. **`INTERNET` и Network Security Configuration — зона C.** Разрешение
   `INTERNET` необходимо клиенту, но манифест и NSC (`cleartextTrafficPermitted="false"`,
   allowlist домена) должен проверить и добавить Role C. Role A не редактирует
   `app/`, `tests/` и манифест.
10. **PostgreSQL в compose без TLS (`sslmode=disable`).** Допустимо только для
    локального контейнера. Production обязан использовать TLS и отдельного
    пользователя БД с минимальными правами.
11. **Только синтетические данные.** Реальные email, пароли и персональные
    данные в репозиторий, тесты и демо не добавляются.
12. **Регистрация подтверждает существование email.** Ответ `409` на занятый
    адрес позволяет перечислять аккаунты. Login при этом отвечает одинаково для
    неизвестного адреса и неверного пароля. Для учебного проекта с
    синтетическими данными `409` принят как требование контракта; в production
    нужен нейтральный ответ и подтверждение email.
13. **Argon2 занимает около 64 MiB на одну проверку.** Rate limit ограничивает
    перебор с одного IP+email, но параллельные запросы с разных адресов могут
    создавать давление на память. Внешний лимит конкурентности на прокси —
    задача инфраструктуры; для учебного развёртывания риск принят.

## 5. Проверки и соответствие приёмке

Команды (модуль `hotel/mobile`, локальный Go из `build/tools/go/bin`):

```bash
go test ./...
go test -race ./...
go vet ./...
go test -tags integration ./internal/auth   # нужен TEST_DATABASE_URL или DATABASE_URL
go build ./cmd/api
```

| Критерий приёмки Role A | Автотест |
|---|---|
| Нельзя войти с неверным паролем | `TestLoginInvalidCredentialsAreGeneric`, `TestDisabledUserCannotLogin` |
| Cookie недоступна из JS | `TestRegisterCreatesGuestAndSetsCookies` (HttpOnly) |
| После logout старая сессия не работает | `TestLogoutRequiresCSRFAndRevokes` |
| `admin`-маршрут недоступен гостю | `TestRequireRole` (`guest` → 403, `admin` → 200) |
| В логах нет паролей и токенов | `TestLoggingMiddlewareDoesNotLogBody` |
| Пароль 11/12/128/129 символов | `TestRegisterPasswordBoundaries`, `TestValidatePasswordBoundaries` |
| Argon2id и malformed hash | `TestHashPasswordAndVerify`, `TestVerifyPasswordRejectsMalformedHashes` |
| Сессия: TTL, отзыв, истечение | `TestSessionLifecycle`, `TestAuthenticateRejectsDisabledUser` |
| CSRF и Origin | `TestLogoutRequiresCSRFAndRevokes`, `TestOriginAllowList`, `TestCSRFProtectPassesWithoutSession` |
| Лимит тела, request ID, security headers, recovery | `TestBodyLimitAndDecodeJSON`, `TestRequestIDMiddleware`, `TestSecurityHeaders`, `TestRecoveryMiddleware` |
| Разбор миграций | `TestSplitStatements`, `TestSplitStatementsRejectsUnterminatedInput` |
| Реальный PostgreSQL (при наличии БД) | `TestPostgresRepository` (build tag `integration`) |

## 6. Чек-лист MASVS для этого контура

- **MASVS-AUTH**: аутентификация и авторизация на сервере; `RequireAuth`,
  `RequireRole`, `UserFromContext`; сессии отзываются; владелец ресурса
  проверяется в домене (B).
- **MASVS-STORAGE**: в репозитории нет секретов и реальных персональных
  данных; хранятся только хеши паролей, сессий и CSRF; `sid` — HttpOnly.
- **MASVS-CRYPTO**: Argon2id с зафиксированными параметрами; соль и ключ из
  `crypto/rand`; сравнение хешей constant-time; никаких самодельных шифров.
- **MASVS-NETWORK**: TLS и NSC — C; API включает `Secure`/HSTS при
  `COOKIE_SECURE=true`; cleartext допустим только в локальном compose.
- **MASVS-CODE**: параметризованный SQL, валидация входа, лимит тела,
  таймауты, зафиксированные зависимости.
- **MASVS-PLATFORM**: WebView и манифест — C; `INTERNET` обоснован клиентом.
- **MASVS-PRIVACY**: синтетические данные; логи без тела и заголовков; аудит
  фиксирует действие, актора, IP и время.
- **MASVS-RESILIENCE**: в клиенте и API нет встроенных секретов; ключи
  развёртывания живут вне репозитория.

## 7. Границы ответственности

- **Role B**: проверка владельца брони (IDOR), ограничение пересечений в
  PostgreSQL, доменные лимиты.
- **Role C**: `targetSdk`, `INTERNET`, NSC, отключение debugging в release,
  TLS-терминация, CI (`govulncheck`), клиентское хранилище и E2E-проверки
  cookie/редиректов.
- **Инфраструктура**: secret store для `DATABASE_URL`, TLS, сетевые лимиты,
  резервное копирование и retention аудита.
