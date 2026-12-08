# Архитектура развертывания и компонентов Web-MVP ВНИРО

**Назначение:** зафиксировать фактический путь запросов, границы ответственности сервисов и физическое размещение Web-MVP для систематизации данных о научно-исследовательских работах филиала ФГБНУ «ВНИРО».

> Целевая модель данных: [схема](../database/proposed-schema.md) и [диаграмма](../database/proposed-schema-idef1x.svg). Компонентная диаграмма ниже описывает прежнюю реализацию и ещё не отражает объединение документов.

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

Внутренний контейнер FastAPI синхронно извлекает текст DOCX/PDF/XLSX/CSV, выполняет локальные NER/embeddings размерности 384 и LLM conclusion/NL/RAG. Python не доступен браузеру и не подключается к PostgreSQL; Go проверяет доступ, выполняет pgvector retrieval и сохраняет результаты/статусы/аудит. RAG получает только найденные разрешённые чанки. Изображения и PDF без текста для AI возвращают `415 unsupported_text_source`, но остаются вложениями. Недоступность контейнера не блокирует обычный CRUD, workflow, документы и аудит; сбой обработки сохраняет предыдущий индекс.

### PostgreSQL / pgvector

Хранит бизнес-таблицы, русские справочники, ревизии, вложения, шаблоны, сгенерированные документы, импортные журналы, аудит и AI-технические сущности. Векторные значения хранятся в `vector`, файлы — в `bytea` с лимитом 20 МБ для вложения.

### Backup volume

Недоступный из браузера защищённый volume для архивов `pg_dump`. Создание, просмотр срока хранения и восстановление выполняются только администратором по серверной процедуре и отражаются в аудите.

### Внешний OpenAI-совместимый provider

Опциональный внешний endpoint для LLM-черновика заключения, NL-фильтров и RAG. URL и ключ находятся только в secrets/environment внутреннего AI-сервиса; provider получает минимальный нормализованный текстовый контекст, но не бинарные вложения. Локальные NER/embeddings не обращаются к provider.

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
| Импорт архива | `POST /api/v1/imports` (`multipart/form-data`) | Browser → Go `imports`; каждый файл отдельная transaction; без вызова AI |
| Отчёт импорта | `GET /api/v1/import-batches/{id}` | Browser → Go → PostgreSQL: created/skipped/errors per file |
| Обычный поиск/сводка | `GET /api/v1/search`, `GET /api/v1/reports/summary` | Browser → Go `reporting` → whitelist filters + parameterized SQL → PostgreSQL |
| NL-поиск | `POST /api/v1/ai/nl-search` | Browser → Go gateway → Python LLM/whitelist → параметризованные CountCards/ListCards с RBAC |
| AI-черновик | `POST /api/v1/ai/conclusion-draft` | Browser → Go разрешённая карточка/чанки → Python LLM → Go result/version/status/sources/audit |
| Обработка вложения | `POST /api/v1/research-cards/{cardID}/attachments/{attachmentID}/process` | Browser → Go RBAC → Python text extraction/local NER/embeddings → Go атомарная индексация |
| Семантический поиск | `POST /api/v1/ai/retrieval` | Browser → Go → Python local query embedding → PostgreSQL cosine retrieval с RBAC |
| RAG | `POST /api/v1/ai/rag-search` | Browser → Go authorized retrieval → Python LLM по найденным чанкам → Go проверка source IDs/result/audit |
| Администрирование | `/api/v1/admin/users`, `/roles`, `/references`, `/templates` | Browser → Go RBAC → PostgreSQL; changes audited |
| Backup | `POST /api/v1/admin/backups`, `GET /api/v1/admin/backups` | Browser → Go admin check → server `pg_dump` → backup volume; no DB connection from browser |

Успешные записи возвращают JSON с ресурсом/операцией и correlation id. Ошибки валидации имеют `4xx`, сбой AI — понятный `5xx`/operation status без утечки ключа; основная транзакция не откатывается из-за недоступного AI.

## 4. Объединённая диаграмма развертывания и компонентов (PlantUML)

Диаграмма совмещает физическое размещение Web-MVP и внутренние компоненты приложения.

```plantuml
@startuml
title Развертывание и компоненты Web-MVP ВНИРО

skinparam componentStyle uml2
skinparam linetype ortho
skinparam shadowing false

node "Рабочий компьютер" as workstation {
  node "Браузер" as browser {
    artifact "React-приложение\nстатические файлы" as web
  }
}

node "Сервер\nDocker Compose" as host {
  node "Прокси" as proxy

  node "Приложение\nAPI" as app {
    component "Аутентификация" as auth
    component "Карточки и согласование" as cards
    component "Импорт документов" as imports
    component "Документы и шаблоны" as documents
    component "Поиск, отчёты и экспорт" as reporting
    component "Журнал аудита" as audit
    component "Шлюз AI" as gateway
    component "Резервное копирование" as backup_cmd
  }

  node "AI-сервис" as ai {
    component "Извлечение текста и NER" as extraction
    component "Векторизация" as embeddings
    component "Поиск и RAG" as rag
  }

  database "PostgreSQL" as db
  folder "Защищённое хранилище" as volume
}

cloud "Внешний LLM-сервис" as provider

web --> proxy : HTTPS
proxy --> app : HTTPS\nREST/JSON
app --> db : протокол PostgreSQL
app --> ai : внутренний HTTP

auth --> audit
cards --> audit
imports --> audit
documents --> audit
reporting --> audit
backup_cmd --> audit
gateway --> audit
ai --> provider : HTTPS\nLLM conclusion/NL/RAG
backup_cmd --> volume : pg_dump
@enduml
```

### Обозначение границ

- `Рабочий компьютер` и `Сервер` — физические узлы развертывания.
- `Приложение` и `AI-сервис` — контейнеры внутри сервера.
- Вложенные `component` — логические модули соответствующего контейнера.
## 5. Отказоустойчивость и безопасность маршрута

- Reverse proxy не публикует PostgreSQL, Python AI или backup volume.
- Go проверяет роль и принадлежность подразделению до каждой операции изменения.
- SQL-запросы параметризованы; NL-поиск допускает только whitelist-фильтры, произвольный SQL от модели запрещён.
- AI-запросы имеют timeout, статус и источник результата в `ai_requests`/`ai_results`; при отказе AI карточки, согласование, документы, импорт без AI и аудит продолжают работать.
- События входа, изменений, переходов статуса, импорта, генерации, AI и backup записываются с actor, entity, before/after и correlation id.

## 6. Связанные документы

- [Дизайн архитектуры](../architecture/2026-12-07-vniro-web-mvp-design.md)
- [Согласованные требования](../requirements/REQUIREMENTS_AGREED.md)
- [Целевая схема данных](../database/proposed-schema.md) и [диаграмма](../database/proposed-schema-idef1x.svg)
- [Прежняя схема IDEF1X/4НФ](../database/DATABASE_SCHEMA_IDEF1X_4NF.md) и [DDL](../database/vniro_schema_erwin.sql)
- [Roadmap реализации](../roadmap/2026-12-07-vniro-web-mvp-roadmap.md)
- [README проекта](../../README.md)
