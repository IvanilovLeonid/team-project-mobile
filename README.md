# Лучшая · бронирование номеров 2.0

Веб-клиент и Android WebView используют один Go API. PostgreSQL хранит сессии, каталог и историю. Сервер встраивает файлы из `app/web` при сборке, поэтому после правок интерфейса его нужно пересобрать. Старый движок в `engine` сохранён для истории версии 1.0.

## Запуск из чистой копии

Понадобятся Git и Docker с Compose v2. Для локального запуска освободите порты 5432 и 8080. Выполняйте команды в Bash. В ещё не опубликованной рабочей копии начните с третьей команды.

```sh
git clone https://github.com/IvanilovLeonid/team-project-mobile.git
cd team-project-mobile
docker compose up --build -d --wait
curl -fsS http://localhost:8080/readyz
```

Откройте [localhost:8080](http://localhost:8080/). Ожидается форма входа. Создайте учебную учётную запись с адресом в домене example.test и паролем от 12 символов. При старте применяются обе миграции и добавляются семь номеров. Том сохраняет историю после `docker compose down`. Для диагностики используйте `docker compose logs api postgres`.

Только локальный Compose использует HTTP с `COOKIE_SECURE=false`. Адрес в браузере должен совпадать с `ALLOWED_ORIGINS`. Для запуска без Docker см. [настройку API](cmd/api/README.md). Понадобятся Go 1.26.12 и PostgreSQL 16 с расширением btree_gist.

## Автоматические проверки

Используйте отдельную учебную базу без броней на ближайшие дни. Пример рассчитан на стандартные настройки локального Compose. Тесты создают синтетические записи. Для race нужен C-компилятор.

```sh
export TEST_DATABASE_URL='postgres://hotel:hotel_local_password@127.0.0.1:5432/hotel?sslmode=disable'
go vet -tags integration ./...
go test -race ./...
go test -race -p 1 -tags integration -count=1 ./internal/...
go build -o hotel-api ./cmd/api
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
python3.12 -m venv .venv
. .venv/bin/activate
python -m pip install -r tests/requirements.txt
python -m playwright install --with-deps chromium
python tests/ui.py
```

Для другого стенда задайте `BASE_URL`, для установленного Chromium — `CHROMIUM` с путём к исполняемому файлу. Снимки перезаписываются в [demo/screenshots](demo/screenshots). При 429 дождитесь окончания окна ограничения запросов. [CI](.github/workflows/ci.yml) поднимает отдельную БД и собирает тестовый APK.

## Android 10 и новее

Нужны JDK 17, Android SDK с `ANDROID_HOME`, platform-tools, Build Tools 36.0.0, платформа 36 и актуальный WebView. У приложения одно разрешение INTERNET для загрузки страницы и запросов API. Принимается только заданный HTTPS-домен на стандартном порту с доверенным системным сертификатом.

1. Разверните сервер за TLS-прокси, направив весь трафик на API. Установите `COOKIE_SECURE=true`, `ALLOWED_ORIGINS=https://ваш-домен`, замените локальные реквизиты БД и пересоздайте сервис. Проверьте /readyz по HTTPS.
2. Задайте `APP_HOST` равным DNS-имени этого стенда без схемы, порта и пути. В CI используйте переменную репозитория с таким же именем. Без неё debug собирается с заглушкой hotel.example.org только для проверки сборки.
3. На отдельном тестовом эмуляторе с пустым профилем выполните команды ниже. Инструментальный тест создаёт пользователя и бронирует № 203, затем отменяет бронь. Успех обозначается строкой PASS.

```sh
sdkmanager 'platforms;android-36' 'build-tools;36.0.0' 'platform-tools'
bash build.sh debug
bash tests/android/build-test.sh
adb install -r build/Luchshaya-debug.apk
adb install -r build/check/checks.apk
adb shell am instrument -w ru.mad.luchshaya.tests/.Scenario
```

Для релиза передайте через защищённое окружение `RELEASE_STORE` (путь к хранилищу), `STORE_PASS`, `KEY_ALIAS`, `KEY_PASS` и реальный `APP_HOST`. Команда `bash build.sh release` запускает R8, выравнивание и подпись, проверяет сертификат и target SDK. Сохраните `build/mapping.txt` отдельно для разбора ошибок. Сверьте SHA-256 сертификата с релизным ключом. На чистом устройстве установите именно `build/Luchshaya-release.apk` и пройдите [ручной сценарий](demo/defense.md). Ключи и пароли в Git не добавляйте.

## Материалы

[Сводка проверок](demo/test-summary.md) · [Защита](demo/defense.md) · [Приёмка](docs/acceptance.md) · [Архитектура](docs/architecture.md) · [Модель угроз](docs/threat-model.md) · [OpenAPI](api/openapi.yaml) · [Использование ИИ](docs/ai-usage.md)
