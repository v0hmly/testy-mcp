# TestY MCP Server

Локальный MCP-сервер на Go для TestY TMS 2.2.1 от YADRO. MCP-клиент запускает бинарник по stdio. Запросы к TestY выполняются с правами пользователя, который выполнил вход.

## Подключение

Для сборки нужен Go 1.27.4. Для хранения сессии на macOS используется Keychain, на Linux — доступный и разблокированный Secret Service в пользовательской сессии D-Bus.

```sh
go build -o ./bin/testy-mcp-server ./cmd/testy-mcp-server
./bin/testy-mcp-server init https://testy.example.org
./bin/testy-mcp-server login
```

Укажите базовый адрес TestY, включая префикс пути, если он используется. HTTP поддерживается на loopback для локального стенда. Для подключения к удалённому TestY используйте HTTPS. Команда `login` покажет выбранный адрес, запросит имя и пароль со скрытым вводом и сохранит персональный TTL-токен в системном хранилище. Срок действия определяет TestY. Для обновления сессии повторите `login`, затем перезапустите процесс MCP в клиенте.

В конфигурации MCP-клиента укажите абсолютный путь к бинарнику. Пример для клиентов с полем `mcpServers`:

```json
{
  "mcpServers": {
    "testy": {
      "command": "/absolute/path/to/bin/testy-mcp-server"
    }
  }
}
```

По умолчанию адрес и сведения о сессии находятся в каталоге `testy-mcp` внутри пользовательской директории конфигурации. Можно задать `TESTY_CONFIG_DIR` для отдельного профиля. Передайте одинаковое значение командам `init`, `login` и процессу MCP. При смене адреса через `init` требуется новый вход.

## Инструменты

| Инструмент | Пример аргументов | Результат |
|---|---|---|
| `search_test_cases` | `{"project_id":7,"query":"backup","page_size":25}` | Поиск по части имени без учёта регистра внутри проекта. Каждый элемент `results` содержит `id`, `name` и `suite_id`. Для следующей страницы передайте `next_page` как `page`. Значение `null` означает конец выдачи. Максимальный размер страницы — 100 |
| `get_test_case` | `{"case_id":42}` | Кейс с проектом, набором, подготовкой и завершением. Текстовый сценарий возвращается в `scenario` и `expected`, пошаговый — в `steps` по порядку `sort_order` |
| `create_test_case` | `{"suite_id":3,"name":"Backup","scenario":"Create a snapshot","expected":"Snapshot exists"}` | Созданный кейс с `id`, `name`, `project_id`, `suite_id` и `is_steps`. Проект определяется по набору |

Для пошагового кейса передайте непустой массив `steps`. Каждый шаг принимает `name`, `scenario` и необязательный `expected`. Порядок элементов задаёт порядок выполнения.

```json
{
  "suite_id": 3,
  "name": "Restore backup",
  "steps": [
    {"name": "Restore", "scenario": "Select a snapshot", "expected": "Restore completes"},
    {"name": "Inspect", "scenario": "Open a restored record", "expected": "Original value"}
  ]
}
```

Оба формата принимают `setup`, `teardown` и JSON-объект `attributes` с пользовательскими полями TestY. В закрытом проекте для чтения нужно право `view_project`, для создания дополнительно нужно `add_testcase`. Если связь оборвалась после отправки запроса на создание, проверьте набор перед повтором.

## Проверки

```sh
go build ./...
go vet ./...
go test ./...
task e2e
```

Для `task e2e` нужны Task v3, работающий Docker с Compose v2 или новее и доступ к источникам зависимостей. Один запуск создаёт отдельный Compose-проект с backend TestY, PostgreSQL, PgBouncer и Redis. Временный Linux-контейнер собирает сервер и запускает MCP-клиент с изолированным Secret Service. Тест создаёт учётные записи и контрольные данные, проверяет все три инструмента по stdio и читает созданные кейсы отдельным REST-клиентом. GitHub Actions запускает ту же команду. При сбое смотрите отчёт в `artifacts/e2e/` или артефакт `testy-e2e-diagnostics` в CI.

Проверяемый релиз TestY — [2.2.1, commit b7dd0ee](https://gitlab-pub.yadro.com/testy/testy/-/commit/b7dd0ee551cbdda47c2644071ed005e476e1d551). Схема именно API v2 доступна по `/api/v2/swagger/?format=openapi` с заголовком `Accept: application/openapi+json`. В браузере откройте `/api/v2/swagger/`. MCP-сервер использует [официальный Go SDK v1.8.0](https://github.com/modelcontextprotocol/go-sdk/tree/v1.8.0).
