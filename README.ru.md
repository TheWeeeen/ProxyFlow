# ProxyFlow

[English](README.md) · **Русский**

[Скачать готовую сборку](https://github.com/TheWeeeen/ProxyFlow/releases) · [Результаты проверок](docs/testing.md)

ProxyFlow запускает независимые локальные HTTP CONNECT, SOCKS5 и mixed-прокси через Mihomo. Профили сохраняют адрес и порт при смене узла. Источники, профили и история измерений хранятся в SQLite.

## Windows x64

1. Распакуйте архив целиком и дважды нажмите **ProxyFlow.exe**. Если Windows нужна среда WebView2, ProxyFlow предложит запустить установщик Microsoft из архива.
2. Дождитесь подготовки Mihomo. При первом запуске ProxyFlow ищет установленный Mihomo или скачивает проверенный официальный релиз. При ошибке загрузки нажмите **Повторить**.
3. Откройте **Подписки**. Вставьте ссылки или выберите локальные файлы. Кнопка **Найти публичные узлы** запустит поиск по включённым источникам каталога.
4. В разделе **Узлы и группы** можно проверить узлы и создать группы. В разделе **Прокси** создайте профиль, выберите правило или группы и скопируйте локальный адрес.
5. **Выйти** и закрытие окна останавливают локальные порты. Данные сохраняются в `%APPDATA%\ProxyFlow`. При обновлении распакуйте новую версию в отдельную папку и запустите новый EXE.

Windows x64 поставляется с `proxyflow-cli.exe` для командной строки. Windows ARM64, Linux и macOS собираются в режиме CLI с браузерной панелью.

## Запуск через CLI

Возьмите архив для своей ОС из [GitHub Releases](https://github.com/TheWeeeen/ProxyFlow/releases) или соберите приложение из исходников с Go 1.27.4 и Node.js 24.

```text
npm ci --prefix web
npm run build --prefix web
go build -o proxyflow ./cmd/proxyflow
```

На Windows используйте `go build -o proxyflow-cli.exe ./cmd/proxyflow`. Для оконной сборки Windows x64 после сборки панели выполните `go build -ldflags '-H windowsgui' -o ProxyFlow.exe ./cmd/proxyflow-desktop`. В примерах ниже `proxyflow` обозначает CLI. Из Windows x64 архива вызывайте `.\proxyflow-cli.exe`. Для подготовки полного архива используйте `scripts/release.ps1 -Platform windows/amd64`.

```text
proxyflow init
proxyflow install-engine
proxyflow doctor
proxyflow import --file /path/to/keys.txt
proxyflow --json servers list
proxyflow proxy create --name browser --type socks5 --port 1080 --server SERVER_ID
proxyflow start
proxyflow status
```

Укажите приложению SOCKS5-прокси `127.0.0.1:1080`. В SOCKS-клиенте включите разрешение доменов через прокси. В curl это `--proxy socks5h://127.0.0.1:1080`. Для HTTP CONNECT используйте профиль `--type http` и настройку HTTP-прокси в клиенте.

`install-engine` устанавливает Mihomo v1.19.34 с проверкой SHA‑256. Путь к уже установленному Mihomo можно задать глобальным флагом `--mihomo` или переменной `PROXYFLOW_MIHOMO`. Каталог данных по умолчанию находится в пользовательском каталоге конфигурации ОС. Для переопределения доступны глобальный флаг `--dir` и переменная `PROXYFLOW_DIR`.

## Импорт и подписки

Импорт поддерживает отдельные и многострочные URI, Base64, YAML/JSON Clash/Mihomo с разделом `proxies` и JSON-массив узлов. Форматы охватывают HTTP(S), SOCKS5, Shadowsocks, VLESS/REALITY (в том числе XHTTP), VMess, Trojan, Hysteria2, TUIC и AnyTLS. WireGuard принимает стандартный `.conf` и YAML/JSON с одним peer. Поддерживаются совместимые исходящие записи из sing-box JSON и клиентские OpenVPN `.ovpn` с inline-сертификатами и ключами. Для OpenVPN с паролем добавьте блок `<auth-user-pass>` с логином и паролем на отдельных строках. Внешние файлы и неподдерживаемые параметры TLS OpenVPN отклоняются; системные команды и маршруты из WireGuard не выполняются. AmneziaWG и многопировые WireGuard `.conf` в этот импорт не входят. DNS WireGuard отправляется через туннель, по умолчанию на `1.1.1.1`. Параметр `dns` принимает список IP-адресов. Неподдерживаемые sing-box outbounds пропускаются с отчётом. CLI `import --strict` отклоняет весь источник при ошибке; обычный `import` и панель сохраняют совместимые записи и сообщают число пропущенных. Разрешённые поля нормализуются, а конфигурации проверяются Mihomo перед записью. Для TLS-узлов можно явно задать `fingerprint` сертификата SHA‑256.

```text
proxyflow subscriptions add --name provider --file /path/to/subscription-url.txt --interval 12h
proxyflow --json subscriptions add --bulk --file /path/to/subscriptions.txt
proxyflow subscriptions list
proxyflow subscriptions edit --name provider --interval 6h
proxyflow subscriptions update
proxyflow subscriptions remove --name provider
```

Обычный файл содержит один HTTPS URL. Для `--bulk` используйте до 32 строк вида `ИМЯ HTTPS_URL`. CLI возвращает результат по каждому источнику. Опустите `--file`, чтобы передать данные через stdin. Пока ProxyFlow запущен, сроки обновления проверяются раз в минуту. При ошибке скачивания, разбора или валидации остаётся предыдущий состав источника. Если запущенный Mihomo отклоняет обновление сохранённой подписки, ProxyFlow восстанавливает её предыдущий состав и отмечает ошибку обновления.

Храните реальные ключи, URL и файлы учётных данных вне репозитория. SQLite хранит исходящие параметры и URL без шифрования. Каталог данных должен быть доступен только вашему пользователю. Значения ключей и URL исключены из ответов CLI и API.

## Категории и постоянные порты

1. В «Подписках» вставьте URL, ключи или выберите файлы. Для одиночного источника можно задать имя; период обновления URL задаётся в часах и меняется в таблице подписок.
2. В «Узлах и группах» создайте группу. Для автоматической категории включите «Добавлять по фильтрам» и задайте страну выхода, источник, протокол, минимальную скорость, задержку или доступность GitHub, Google, YouTube, ChatGPT. Ручные узлы и подгруппы также входят в состав группы.
3. Нажмите «Создать прокси» рядом с группой. Выберите HTTP, SOCKS5 или mixed и стратегию; приложение предложит свободный локальный порт.
4. Скопируйте адрес в нужное приложение. Несколько профилей работают одновременно, адрес и порт не меняются при выборе нового узла. Когда подходящих маршрутов нет, трафик профиля блокируется.

Например: `127.0.0.1:1080` — Smart, `:1081` — Германия, `:1082` — GitHub, `:1083` — по скорости. Фактические свободные порты выбираются при создании. Встроенный HTTP и SOCKS5 работают только для приложений, которые явно настроены на этот прокси. TUN и изменение системного прокси не используются.

Категории по локации, скорости и сервисам наполняются после подробных измерений. Для новых партий серверов они запускаются автоматически, когда включён автоматический профиль; можно также проверить отмеченные узлы вручную. Замеры выполняются порциями, поэтому большой список обрабатывается постепенно. Страна определяется по выходному IP; HTTP 2xx/3xx в фильтре сервиса подтверждает ответ сайта, но не вход в аккаунт или работу всех его функций. В таблице узлов доступны HTTP-результаты проверок.

## Маршрутизация и проверки

```text
proxyflow proxy create --name smart --type mixed --port 1081 --mode smart
proxyflow proxy edit --name smart --policy /path/to/policy.json
proxyflow servers test
proxyflow servers test --id SERVER_ID --full
proxyflow --json routing status
```

Режимы `manual`, `smart`, `fastest`, `low-latency`, `stable`, `failover`, `load-balance`, `custom` доступны через `--mode` или поле `mode` в JSON. Для смены вручную задайте `--mode manual --server SERVER_ID`. Для `failover` массив `candidates` задаёт очередность. Для `load-balance` выбранная группа распределяет новые соединения по кругу. Открытые соединения могут потребовать переподключения.

Пример политики для узлов из заданной подписки.

```json
{
  "mode": "custom",
  "source": "provider",
  "protocol": "vless",
  "country": "DE",
  "service": "github",
  "min_mbps": 5,
  "max_latency_ms": 250,
  "min_success": 0.8,
  "weights": {"stability": 4, "latency": 2, "speed": 1}
}
```

Лёгкие проверки выполняются параллельно через измеряемые узлы. Полные измеряют время соединения, задержку, приблизительную скорость, IP и страну выхода и HTTP-статусы GitHub, Google, YouTube и ChatGPT. HTTP-ответ показывает достижимость сервиса. Для пользовательского HTTPS-адреса установите `PROXYFLOW_SERVICE_URL` перед запуском и выберите фильтр `custom`. `PROXYFLOW_PROBE_BYTES` задаёт объём загрузки и отдачи в одной полной проверке от 0 до 262144 байт на направление. При нуле измерения скорости выключены. По умолчанию используется 65536 байт. Планировщик проверяет ограниченное число узлов за один проход. История хранится семь дней.

Два подряд неуспешных измерения исключают узел из автоматического маршрута. Для исправного маршрута действуют удержание 45 секунд и порог улучшения. Если подходящих узлов нет, запросы на порту профиля отклоняются. Публичный узел участвует в ручном или автоматическом выборе, когда профиль явно разрешает публичные узлы, а узел успешно прошёл недавнюю HTTPS-проверку через Mihomo.

Включите `proxy edit --name browser --auth`, чтобы требовать учётные данные. До включения поместите JSON с полями `username` и `password` в файл `auth/browser.json` внутри защищённого каталога данных. После изменения этого файла выполните `proxyflow restart`. Управление профилем доступно через `proxy start`, `proxy stop`, `proxy remove` и `proxy list`.

## Discovery

Встроенный каталог содержит Free Nodes Radar, morpheusadam Lite и V2RayRoot VLESS. В разделе «Подписки» можно включать и отключать эти источники и добавлять опубликованные HTTPS-адреса. После импорта узлы проходят отдельные проверки трафика. Регистрируйте источники, издатель которых явно предназначил для публичного распространения.

```text
proxyflow discovery add --name community --file /path/to/published-url.txt
proxyflow discovery add --name repo-list --github OWNER/REPO --ref main --path lists/proxies.yaml
proxyflow discovery scan --name community --github OWNER/REPO --ref main --path lists
proxyflow discovery sources
proxyflow discovery run --name community
```

Discovery сканирует указанный каталог GitHub, пытается импортировать до 32 подходящих файлов и регулярно обновляет сохранённые источники. Статистика показывает число импортированных и недавно доступных узлов. При импорте публичные узлы разрешаются в проверенные публичные IP. Приватные и локальные адреса источников и публичных узлов отклоняются. Для частных подписок используйте `subscriptions`.

## Панель и REST API

После `proxyflow start` вызовите `proxyflow dashboard`. Откройте URL и выберите файл локальной сессии `supervisor.json`, указанный CLI. Токен читается браузером и хранится в памяти открытой вкладки. По завершении сеанса обновится файл и потребуется новое подключение. Панель показывает прокси, серверы, подписки, Discovery, маршруты, измерения, журнал и настройки.

REST слушает только loopback и требует Bearer-токен сессии. Доступны `GET /api/status`, `/api/inventory`, `/api/routing`, `/api/history`, `/api/sources`, `/api/logs` и `/api/config`. Для управления используются `POST /api/import`, `POST /api/probes`, `POST /api/profiles`, `PUT /api/profiles/{name}`, `DELETE /api/profiles/{name}`, `POST /api/sources`, `DELETE /api/sources/{name}` и `POST /api/sources/{name}/refresh`. `PUT /api/sources/{name}` с `interval_minutes` меняет период обновления без повторной загрузки. Журнал событий хранится в памяти фонового процесса.

## VPS через Docker и SSH

На Linux VPS соберите контейнер и инициализируйте отдельный том. Сетевой режим host даёт доступ к loopback VPS для локального SSH-forwarding. Слушатели ProxyFlow остаются на loopback.

```sh
docker build -t proxyflow .
docker volume create proxyflow-data
docker run --rm --network host -v proxyflow-data:/var/lib/proxyflow proxyflow install-engine
docker run -d --name proxyflow --network host -v proxyflow-data:/var/lib/proxyflow proxyflow
```

Управляйте экземпляром через `docker exec proxyflow proxyflow` и CLI-команды. После создания профиля на порту 1080 подключайтесь с доверенного клиента через SSH с настроенной аутентификацией.

```sh
ssh -N -L 127.0.0.1:1080:127.0.0.1:1080 user@SERVER
```

Приложению на клиенте укажите `127.0.0.1:1080`. Контейнер исполняется от отдельного непривилегированного UID. На VPS с несколькими пользователями включите авторизацию профилей.

## Проверка панели

Для воспроизводимого браузерного прогона установите необязательный Python-пакет `playwright` и его Chromium (`python -m playwright install chromium`), соберите CLI и выполните:

```text
python tests/ui_smoke.py --cli /path/to/proxyflow --mihomo /path/to/mihomo
```

Стенд использует отдельный временный каталог, синтетические loopback-профили и закрывает свой экземпляр после проверки. Он проверяет импорт файла, частичный отказ, категорию по сервису и стране, создание прокси, сохранение настроек и мобильную ширину. Снимки по умолчанию сохраняются в `.cache/ui-smoke`.

## Тесты и выпуск

```text
go test ./...
go vet ./...
go -C tests/wireguard test
```

Для сетевых тестов укажите абсолютные пути к CLI и установленному Mihomo в `PROXYFLOW_TEST_CLI` и `PROXYFLOW_TEST_MIHOMO`. Тесты запускают контролируемые процессы только на loopback. Для выпуска шести архивов и файла SHA‑256 после сборки панели выполните `pwsh ./scripts/release.ps1 -Version 0.1.0-rc.1`.

Проверки по ОС и протоколам перечислены в [docs/testing.md](docs/testing.md). Схема работы и лицензии описаны в [ARCHITECTURE.md](ARCHITECTURE.md).
