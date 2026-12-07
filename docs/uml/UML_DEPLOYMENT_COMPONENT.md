# Архитектура развертывания и компонентов Web-MVP ВНИРО

**Назначение:** зафиксировать фактический путь запросов, границы ответственности сервисов и физическое размещение Web-MVP для систематизации данных о научно-исследовательских работах филиала ФГБНУ «ВНИРО».

## 1. Принятые границы

- Пользователь работает в актуальном Chrome, Edge или Firefox через React/TypeScript SPA.
- Внешняя точка входа — reverse proxy с HTTPS. Браузер никогда не подключается к PostgreSQL.
- Go-приложение — единый API-монолит: REST/JSON, OpenAPI, аутентификация, RBAC, карточки и workflow, импорт, документы, отчёты, аудит и AI gateway.
- PostgreSQL 16+ — единственное прикладное хранилище. Табличные данные, шаблоны, вложения и готовые документы хранятся в `bytea`; `pgvector` используется для векторного поиска.
- Python AI-сервис вызывается Go API по внутреннему HTTP API. Внешний OpenAI-совместимый provider вызывается только по явному действию пользователя и никогда не получает ключ из браузера.
- Резервная копия запускается администратором через Go API; серверный `pg_dump` пишет архив в защищённый backup volume. Retention — семь ежедневных копий.

## 2. Узлы развертывания

### Browser

Браузер загружает статические React-ассеты и обращается только к HTTPS-адресам reverse proxy. Все прикладные ответы — JSON, кроме потоковой загрузки готового DOCX/XLSX/CSV и файловых вложений.

### Reverse proxy

Терминирует TLS, применяет базовые лимиты размера/скорости, раздаёт React static assets и проксирует `/api/` в Go API. PostgreSQL и Python AI наружу не публикуются.

### Go application

Контейнер Go содержит HTTP-сервер (`net/http` + `chi`) и компоненты:

1. `auth` — login, сессия/токен, RBAC;
2. `cards/workflow` — карточки НИР, пробы, показатели, ревизии и переходы статусов;
3. `imports` — пофайлово атомарный импорт DOCX с отчётом;
4. `documents` — версионированные шаблоны и генерация DOCX;
5. `reporting` — фильтры, сводки и экспорт;
6. `audit` — неизменяемые события действий;
7. `ai_gateway` — явные AI-запросы, privacy-фильтр, таймауты и журналирование.

Go API использует PostgreSQL через `pgx`/`sqlc`, а для файловых операций читает и пишет `bytea` в рамках серверных транзакций.

### Python AI service

Внутренний контейнер FastAPI предоставляет отдельные операции OCR/NER, эмбеддинги, тематическую/векторную выдачу и RAG. Сервис не имеет пользовательского доступа к PostgreSQL; Go передаёт только минимально необходимый контекст и сохраняет результат/статус операции в своей БД. Недоступность контейнера не блокирует обычный CRUD, workflow, документы и аудит.

### PostgreSQL / pgvector

Хранит бизнес-таблицы, русские справочники, ревизии, вложения, шаблоны, сгенерированные документы, импортные журналы, аудит и AI-технические сущности. Векторные значения хранятся в `vector`, файлы — в `bytea` с лимитом 20 МБ для вложения.

### Backup volume

Недоступный из браузера защищённый volume для архивов `pg_dump`. Создание, просмотр срока хранения и восстановление выполняются только администратором по серверной процедуре и отражаются в аудите.

### Внешний OpenAI-совместимый provider

Опциональный внешний endpoint для LLM-черновика заключения и NL-поиска. URL и ключ находятся только в secrets/environment Go API; вложения и лишние персональные данные не отправляются.

## 3. Фактические пути запросов

Во всех путях ниже `{id}` — целочисленный идентификатор, а `{revision_id}` — идентификатор ревизии. Браузер отправляет `Authorization`/сессионный cookie и JSON, если не указано иное.

| Сценарий | HTTP-путь | Реальный маршрут |
|---|---|---|
| SPA | `GET /`, `GET /assets/*` | Browser → HTTPS reverse proxy → React static assets |
| Вход | `POST /api/v1/auth/login` | Browser → proxy → Go `auth` → PostgreSQL; token/session возвращается в JSON |
| Текущий пользователь | `GET /api/v1/me` | Browser → proxy → Go `auth` → PostgreSQL |
| Реестр карточек | `GET /api/v1/research-cards?from=&to=&water_body_id=&fish_species_id=&status=` | Browser → Go `cards/workflow` → parameterized SQL → PostgreSQL |
| Создание/изменение черновика | `POST /api/v1/research-cards`, `PATCH /api/v1/research-cards/{id}` | Browser → Go validation/RBAC → PostgreSQL transaction → `audit` |
| Ревизии | `GET /api/v1/research-cards/{id}/revisions`, `POST /api/v1/research-cards/{id}/revisions` | Browser → Go `cards/workflow` → PostgreSQL; утверждённая карточка не меняется |
| Согласование | `POST /api/v1/research-cards/{id}/submit`, `/return`, `/approve`, `/archive` | Browser → Go workflow/RBAC → PostgreSQL transaction → audit; `/return` требует comment |
| Пробы/показатели | `POST/PATCH /api/v1/research-cards/{id}/samples`, `/measurements` | Browser → Go validation → PostgreSQL; значения нормативов берутся из справочников |
| Вложение | `POST /api/v1/research-cards/{id}/attachments` (`multipart/form-data`) | Browser → Go type/20 MB check → PostgreSQL `bytea` → audit |
| Генерация документа | `POST /api/v1/research-cards/{id}/documents` | Browser → Go `documents` → PostgreSQL template + data → generated `bytea`; JSON job/result |
| Скачивание документа | `GET /api/v1/documents/{id}/download` | Browser → Go → PostgreSQL `bytea` → streamed DOCX/XLSX/CSV |
| Импорт архива | `POST /api/v1/import-batches` (`multipart/form-data`) | Browser → Go `imports`; каждый файл отдельная transaction; Python OCR/NER — опциональный internal call |
| Отчёт импорта | `GET /api/v1/import-batches/{id}` | Browser → Go → PostgreSQL: created/skipped/errors per file |
| Обычный поиск/сводка | `GET /api/v1/search`, `GET /api/v1/reports/summary` | Browser → Go `reporting` → whitelist filters + parameterized SQL → PostgreSQL |
| NL-поиск | `POST /api/v1/ai/search` | Browser → Go `ai_gateway` → Python retrieval and/or external LLM; validated whitelist filters → PostgreSQL; operation logged |
| AI-черновик | `POST /api/v1/research-cards/{id}/ai-conclusion` | Browser → Go privacy filter → Python RAG and optional external LLM → Go stores result/version/status/sources |
| Администрирование | `/api/v1/admin/users`, `/roles`, `/references`, `/templates` | Browser → Go RBAC → PostgreSQL; changes audited |
| Backup | `POST /api/v1/admin/backups`, `GET /api/v1/admin/backups` | Browser → Go admin check → server `pg_dump` → backup volume; no DB connection from browser |

Успешные записи возвращают JSON с ресурсом/операцией и correlation id. Ошибки валидации имеют `4xx`, сбой AI — понятный `5xx`/operation status без утечки ключа; основная транзакция не откатывается из-за недоступного AI.

## 4. Диаграмма развертывания (PlantUML)

```plantuml
@startuml
title Развертывание Web-MVP ВНИРО

skinparam componentStyle uml2
skinparam linetype ortho
skinparam shadowing false

node "Рабочий ПК" as workstation {
  node "Актуальный Chrome / Edge / Firefox" as browser {
    artifact "React + TypeScript SPA\nstatic assets" as spa
  }
}

node "Linux host\nDocker Compose" as host {
  node "Reverse proxy\nTLS / HTTPS" as proxy
  node "Go application\nREST/JSON + OpenAPI" as go
  node "Python AI container\nFastAPI internal HTTP" as ai
  database "PostgreSQL 16+\npgvector" as postgres
  folder "Protected backup volume\n7 daily pg_dump copies" as backup
}

cloud "OpenAI-compatible\nLLM provider (optional)" as llm

browser --> proxy : HTTPS
proxy --> spa : GET /
proxy --> go : /api/*\nREST/JSON
go --> postgres : PostgreSQL protocol\nTLS/internal network
go --> ai : Internal AI HTTP\nOCR/NER/embeddings/RAG
go --> llm : HTTPS\nexplicit AI action only
go --> backup : server-side pg_dump\nadmin operation

note right of postgres
  bytea: attachments,
  templates, generated documents
end note
note bottom of browser
  No direct connection
  to PostgreSQL
end note
@enduml
```

## 5. Компонентная диаграмма (PlantUML)

```plantuml
@startuml
title Компоненты Go API и Python AI

skinparam componentStyle uml2
skinparam linetype ortho
skinparam shadowing false

actor "Пользователь" as user
component "React SPA" as react
component "Reverse proxy\nTLS" as proxy
package "Go application" {
  component "Auth" as auth
  component "Cards / Workflow\n+ revisions" as cards
  component "Imports\nper-file atomic" as imports
  component "Documents\nversioned templates" as documents
  component "Reporting\nsearch / summary / export" as reporting
  component "Audit" as audit
  component "AI Gateway\nprivacy + timeout + status" as gateway
  component "Backup command\nserver-side pg_dump" as backup_cmd
}
package "Python AI service" {
  component "OCR / NER" as ocr
  component "Embeddings" as embeddings
  component "Retrieval / RAG" as rag
}
database "PostgreSQL + pgvector\nbytea file store" as db
cloud "External OpenAI-compatible\nprovider" as provider
folder "Backup volume" as volume

user --> react
react --> proxy : HTTPS
proxy --> auth : REST/JSON
proxy --> cards : REST/JSON
proxy --> imports : REST/JSON + multipart
proxy --> documents : REST/JSON
proxy --> reporting : REST/JSON
proxy --> gateway : explicit AI actions

auth --> db
cards --> db
cards --> audit
imports --> db
imports --> ocr : optional internal HTTP
imports --> audit
documents --> db
documents --> audit
reporting --> db
reporting --> audit
gateway --> ocr
gateway --> embeddings
gateway --> rag
gateway --> provider : HTTPS, if enabled
gateway --> db : ai_requests/results\nsources + vectors
auth --> audit
backup_cmd --> volume : admin operation\n7 daily copies

note right of provider
  API key remains in Go secrets.
  Attachments and excess PII
  are not sent.
end note
note bottom of db
  Browser has no database edge.
end note
@enduml
```

## 6. Отказоустойчивость и безопасность маршрута

- Reverse proxy не публикует PostgreSQL, Python AI или backup volume.
- Go проверяет роль и принадлежность подразделению до каждой операции изменения.
- SQL-запросы параметризованы; NL-поиск допускает только whitelist-фильтры, произвольный SQL от модели запрещён.
- AI-запросы имеют timeout, статус и источник результата в `ai_requests`/`ai_results`; при отказе AI карточки, согласование, документы, импорт без AI и аудит продолжают работать.
- События входа, изменений, переходов статуса, импорта, генерации, AI и backup записываются с actor, entity, before/after и correlation id.

## 7. Связанные документы

- [Дизайн архитектуры](../architecture/2026-12-07-vniro-web-mvp-design.md)
- [Согласованные требования](../requirements/REQUIREMENTS_AGREED.md)
- [Реляционная схема IDEF1X/4НФ](../database/DATABASE_SCHEMA_IDEF1X_4NF.md)
- [PostgreSQL DDL](../database/vniro_schema_erwin.sql)
- [Roadmap реализации](../roadmap/2026-12-07-vniro-web-mvp-roadmap.md)
- [README проекта](../../README.md)