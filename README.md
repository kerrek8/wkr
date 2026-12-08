# Web-MVP ВНИРО

Информационная система систематизации и хранения данных о научно-исследовательских работах филиала ФГБНУ «ВНИРО». Целевой релиз — серверное приложение с русским интерфейсом: карточки НИР, согласование, документы, исторический импорт, поиск/сводки/экспорт, администрирование и аудит.

Целевая модель данных — [обновлённая схема](docs/database/proposed-schema.md) и её [диаграмма](docs/database/proposed-schema-idef1x.svg). Приложение, миграции и документы о прежней схеме пока не приведены к ней; приведённые ниже сведения об их текущем устройстве не являются описанием новой реализации.

## Архитектура

```text
Chrome / Edge / Firefox
        │ HTTPS
Reverse proxy (TLS, static React assets)
        │ REST/JSON /api/v1/*
Go API-монолит (auth, cards/workflow, imports, documents,
               reporting, audit, AI gateway)
        ├── PostgreSQL 16+ + pgvector
        │     └── bytea: вложения, шаблоны, готовые документы
        └── Python AI service (text extraction, local NER/embeddings)
              └── OpenAI-совместимый endpoint (LLM: conclusion/NL/RAG)
```

Браузер никогда не обращается к PostgreSQL напрямую. Основная работа продолжается при недоступности AI; AI-операция получает явный статус ошибки и записывается в журнал.

### Проектная структура

```text
backend/
  cmd/api/                 # composition root
  internal/config/         # environment configuration
  internal/database/       # pgx pool
  internal/dto/            # HTTP request/response DTO
  internal/httpapi/        # Chi handlers and routing
  internal/service/        # application services
  internal/store/          # generated sqlc package
  queries/                 # sqlc query source
  migrations/              # golang-migrate numbered forward SQL migrations
  sqlc.yaml
ai/
  app/config.py            # bounded model and processing settings
  app/extraction.py        # bounded DOCX/PDF/XLSX/CSV text extraction
  app/api/                 # FastAPI transport routers
  app/domain/              # contracts, filters, provenance, errors
  app/pipelines/           # document processing, conclusion, NL-search, RAG
  app/providers/           # cached local models and OpenAI-compatible LLM adapter
  tests/
```

Go persistence code is generated from `backend/queries` and `backend/migrations` with `sqlc generate`; the generated `internal/store` package is used by the session/auth service. HTTP handlers exchange explicit DTOs and do not expose generated database rows as the public API.

## Стек

- **API:** актуальный Go, `net/http` + `chi`, `pgx`, `sqlc`, SQL-миграции, `slog`, OpenAPI.
- **Web:** React + TypeScript + Vite, TanStack Query, React Hook Form/Zod и доступный компонентный UI.
- **Данные:** PostgreSQL 16+ с `pgvector`; физические имена и поля — `snake_case`; `INT` для бизнес-сущностей, `BIGINT` для аудита, файловых, импортных и AI-технических журналов.
- **AI:** Python 3.12+, FastAPI, Pydantic, python-docx/pypdf/openpyxl, Transformers/Sentence Transformers и CPU PyTorch.
- **Эксплуатация:** Docker Compose, reverse proxy, HTTPS, structured logs, health/readiness endpoints, secrets/environment.

Конкретные версии пакетов будут закреплены в manifests во время реализации.

## Функциональные границы

1. Карточка НИР с пробами, показателями, вложениями и справочниками.
2. Согласование: `Черновик → На проверке → Утверждено → Архив`; возврат требует комментария, исправление утверждённой карточки создаёт новую ревизию.
3. Генерация DOCX по версионированным серверным шаблонам.
4. Пользовательский пакетный импорт архивных DOCX с пофайловой атомарностью и отчётом созданных, пропущенных и ошибочных файлов.
5. Параметризованный поиск, сводки и экспорт XLSX/CSV.
6. Администрирование пользователей, ролей, справочников, шаблонов, аудита и backup.
7. Явные синхронные AI-действия через Go session/RBAC gateway: обработка вложений, локальные NER/embeddings, pgvector retrieval, черновик заключения, NL-поиск и RAG по разрешённым источникам.

Роли: **Исследователь**, **Заведующий лабораторией**, **Администратор**. Организация — один филиал с подразделениями. Нормативные формулы и пороги хранятся как конфигурируемые справочники и не считаются утверждёнными до подтверждения источников.

## Структура документации

- [Дизайн архитектуры](docs/architecture/2026-12-07-vniro-web-mvp-design.md) — принятые решения и технологический стек.
- [Согласованные требования](docs/requirements/REQUIREMENTS_AGREED.md) — функциональный и нефункциональный контракт.
- [Целевая схема данных](docs/database/proposed-schema.md) и [диаграмма](docs/database/proposed-schema-idef1x.svg) — выбранный вариант для дальнейшей проработки.
- Экспорт целевой схемы из ERwin (IDEF1X): [PNG](docs/database/proposed-schema-erwin.png), [PDF](docs/database/proposed-schema-erwin.pdf), [редактируемая модель](docs/database/proposed-schema-erwin.erwin).
- [Предыдущая схема IDEF1X/4НФ](docs/database/DATABASE_SCHEMA_IDEF1X_4NF.md) и [DDL PostgreSQL](docs/database/vniro_schema_erwin.sql) — прежняя физическая модель, не реализация целевой схемы.
- [ERwin-модель](docs/database/erwin/1.erwin) — бинарная модель и резервная копия.
- [Русские логические имена ERwin](docs/database/erwin/vniro_logical_names_ru.csv) — 37 сущностей и 342 атрибута с русскими подписями.
- [SQL-источник ERwin на русском](docs/database/erwin/vniro_schema_logical_ru.sql) — схема с русскими комментариями таблиц и полей для импорта в ERwin.
- [UML развертывания и компонентов](docs/uml/UML_DEPLOYMENT_COMPONENT.md) — request paths и PlantUML.
- [Roadmap](docs/roadmap/2026-12-07-vniro-web-mvp-roadmap.md) — последовательность вех и критерии приёмки.
- `docs/user/` — baseline-шаблоны и фактические пользовательские документы.
- [VPS runbook](docs/deployment/VPS_RUNBOOK.md) — запуск, host Nginx, backup и rollback-проверки.
- `backend/migrations/` — `*.up.sql` для golang-migrate v4.18.2; Compose применяет их перед запуском API. Для существующей БД обязательна ручная проверка истории по [runbook](docs/deployment/VPS_RUNBOOK.md).
- [OpenAPI](backend/openapi.yaml) — HTTP-контракт API.

## Запуск (локальная проверка и VPS)

Сервисы запускаются через Docker Compose. Reverse proxy не входит в Compose:
на VPS используется установленный Nginx, который проксирует HTTPS на
`127.0.0.1:8081` (API) и `127.0.0.1:8082` (SPA). Пример конфигурации:
`deploy/nginx/vniro.conf.example`.

```bash
cp .env.example .env
# для локального HTTP установите COOKIE_SECURE=false
# заполнить POSTGRES_PASSWORD, DATABASE_URL и при необходимости LLM_*
docker compose up --build -d
```

Демо-пользователи после чистой инициализации БД:

- `admin / ChangeMe123!`
- `researcher / Researcher123!`
- `manager / Manager123!`

На VPS обязательно замените демонстрационные пароли и оставьте `COOKIE_SECURE=true`.

После настройки host Nginx:

```bash
curl -fsS https://<domain>/healthz
curl -fsS https://<domain>/readyz
```

Для локальной разработки доступны:

```bash
# API
cd backend && go run ./cmd/api

# SPA
cd frontend && bun install && bun run dev

# AI service
cd ai && python -m uvicorn app.main:app --reload
```

Проверки:

```bash
# все тесты и проверки
task test

# генерация sqlc
task generate

# PostgreSQL integration tests (требуется VNIRO_TEST_DATABASE_URL или DATABASE_URL)
task test:backend:integration
```

Для демонстрации на VPS используйте `docker compose up --build -d`, затем
настройте host Nginx из `deploy/nginx/vniro.conf.example`. PostgreSQL и AI
не публикуются наружу.

## Конфигурация и данные

Секреты не коммитятся: пароль PostgreSQL, ключ сессии, URL/ключ внешнего LLM, сертификаты reverse proxy и параметры backup передаются environment/secrets. Вложения разрешены только DOCX/PDF/XLSX/CSV/JPEG/PNG, максимум 20 МБ каждый; содержимое и документы хранятся в PostgreSQL `bytea`.

AI-обработка запускается отдельным запросом после загрузки: DOCX/PDF/XLSX/CSV извлекаются локально, NER и embeddings вычисляются локальными моделями; Go атомарно заменяет чанки вложения и выполняет авторизованный cosine retrieval в PostgreSQL. Изображения JPEG/PNG сохраняются и скачиваются как обычные вложения, но для AI, как и PDF без текстового слоя, возвращают `415 unsupported_text_source`.

Внутренний Python API не публикуется для браузера. LLM получает только нормализованный контекст разрешённой карточки и найденные текстовые фрагменты; бинарные вложения не передаются внешнему provider. NL-фильтры проходят whitelist-проверку и выполняются параметризованным поиском. При пустом retrieval RAG возвращает `no_verified_sources`; при сбое AI предыдущий индекс сохраняется, обычные CRUD/workflow не зависят от AI.

Локальные defaults: `NER_MODEL=Davlan/xlm-roberta-base-ner-hrl`, `EMBEDDING_MODEL=sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2`, `EMBEDDING_DIMENSIONS=384`, `AI_DEVICE=cpu`. `HF_HOME` задаёт постоянный Hugging Face cache; первый вызов требует загруженных моделей или доступа к их репозиториям. Лимиты задаются `LLM_TIMEOUT_SECONDS`, `AI_MAX_CHUNKS`, `AI_MAX_TEXT_BYTES`; модели кэшируются в процессе, а cache сохраняется в Docker volume.

Backup запускается из админки серверным `pg_dump` в защищённый volume; хранится семь ежедневных копий. Обычные пользователи не удаляют бизнес-записи физически: применяются архивирование и деактивация. Контролируемое удаление файлов и служебных данных администратором обязательно отражается в аудите.

Исторический архив импортирует пользователь. Приложение предоставляет парсер, mapping/profile и пофайловый отчёт, но не обещает автоматически очистить неизвестные форматы.

## Демонстрационный сценарий

Вход → создание карточки с пробой и показателями → явный AI-черновик → отправка на проверку → возврат с комментарием или утверждение → новая ревизия при исправлении → генерация DOCX → импорт архивного файла → поиск/сводка → XLSX/CSV → аудит → backup.

Поддерживаются актуальные Chrome/Edge/Firefox на рабочих ПК; интерфейс русский, даты отображаются в `Europe/Moscow`, timestamps в БД — UTC. Mobile-first и офлайн-режим не входят в MVP.
