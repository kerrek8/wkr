# План: привести схему и код к текущему приложению

## Цель

Упростить активную схему и связанные области кода/документации без потери действующих сценариев. Переписать базовые миграции для чистой установки, удалить неподдерживаемые сущности вложений и три таблицы без потребителей, сохранить импорт, генерацию документов, аудит, AI по карточкам/документам и внутренний DOCX/NER pipeline для будущего импорта.

## Global Constraints

- Реализовывать на текущей feature-ветке; не включать в изменения пользовательские правки и приватные QA-файлы.
- Не читать, менять или удалять `docs/user/`, приватные матрицы/отчёты и локальные артефакты.
- Сначала добавлять/обновлять проверку, затем менять реализацию; не оставлять тесты, которые закрепляют удаляемый контракт вложений.
- Переписанные `0001`–`0003` предназначены только для новой чистой БД. Не запускать миграции, reset или destructive-команды на пользовательской/развёрнутой БД версии 5; отдельный upgrade-путь вне scope.
- Не удалять неупомянутые сущности/файлы без доказанного отсутствия потребителей и roadmap-задач. `import_files`, NER для импортного DOCX, embeddings карточек/сгенерированных документов и связанные исторические FK сохранить.
- После завершения каждого небольшого логического блока выполнить его указанные проверки; полный набор регрессии выполнить только после последних изменений.
- Roadmap помечать выполненным только для реально завершённой в этой работе вехи; не менять статусы ещё не выполненных функций.

## Review Focus

- Чистая установка из `0001`–`0003` отражает одну актуальную схему: `validated` и nullable `examined_count` в базе; без `attachments`, `normative_values`, `research_sampling_dates`, `research_executors` и `document_embeddings.attachment_id`.
- Удаление вложений не ломает JSON карточки, SQLC, AI retrieval карточек/сгенерированных документов, историю импорта, документогенерацию или права доступа.
- Внутренний AI DOCX/NER контракт использует `import_file_id`; embeddings импортных документов не записываются в таблицу RAG.
- Все ссылки `ON DELETE RESTRICT`, включая batch/file/error, import-file/card и generated-document/card/template/creator, сохранены.
- Сопровождаемая документация не обещает миграцию БД версии 5, неподдерживаемые вложения или устаревшие маршруты.

## Задачи

## Task 1: Зафиксировать и внедрить актуальную чистую схему

**Файлы:** `backend/internal/integration/schema_shape_test.go` (новый), `backend/migrations/0001_schema.up.sql`, `backend/migrations/0003_local_ai_index.up.sql`; удалить up-файлы миграций `0004_import_file_validated_status` и `0005_nullable_examined_count`.

**Шаги (TDD):**
1. Добавить интеграционный тест, который после миграций проверяет отсутствие `attachments`, `normative_values`, `research_sampling_dates`, `research_executors` и `document_embeddings.attachment_id`; nullable `fish_samples.examined_count`; статус `validated`; сохранённые FK/`ON DELETE RESTRICT` для импорта, ошибок и generated documents.
2. Запустить тест на временной PostgreSQL/pgvector до изменения миграций.

**Команда RED:** `VNIRO_INTEGRATION=1 go test ./internal/integration -run '^TestCurrentSchemaShape$' -count=1` из `backend/`.
**Expected:** тест падает только на перечисленных устаревших таблицах/колонке текущей схемы.

3. Встроить `validated` и nullable `examined_count` в `0001`; удалить четыре неиспользуемые таблицы, attachment constraints/indexes/seeds и attachment source из embeddings.
4. В `0003` сохранить vector dimension 384, AI audit/prompt/pipeline seed и защиту несовместимых legacy vectors; изменить только up-файл. В репозитории используется up-only формат миграций, down-файлы не добавлять.
5. Удалить up-файлы `0004`/`0005`, сохранив импортные/generated-document FK и RESTRICT-поведение.

**Команда GREEN:** повторить команду `TestCurrentSchemaShape` выше.
**Expected:** тест проходит; схема соответствует всем проверяемым контрактам.

**Проверка блока:** `VNIRO_INTEGRATION=1 go test ./internal/integration -run '^(TestCurrentSchemaShape|TestLocalAIMigrationRejectsIncompatibleStoredVectors)$' -count=1` из `backend/` на той же временной БД.
**Expected:** обе проверки проходят; migration history с нуля применяется без обращения к БД приложения.

## Task 2: Удалить attachment SQL/API-зависимости и пересобрать SQLC

**Файлы:** `backend/queries/files_ai.sql`, `backend/queries/cards.sql`, `backend/internal/httpapi/ai_operations.go`, `backend/internal/httpapi/ai_validation.go`, `backend/internal/httpapi/ai_gateway_test.go`, `backend/internal/integration/ai_integration_test.go`, SQLC-generated файлы в `backend/internal/store/`.

**Шаги (TDD):**
1. Обновить AI gateway/integration assertions так, чтобы разрешались только card/document retrieval sources; сохранить проверки отклонения чужих источников и покрытие retrieval по сгенерированным документам.
2. Запустить затронутые тесты до изменения реализации.

**Команда RED:** `go test ./internal/httpapi -run 'AI|Source' -count=1` из `backend/`.
**Expected:** обновлённые тесты не компилируются или падают на старых attachment source/query полях.

3. Удалить queries для хранения/чтения/удаления вложений, attachment embeddings и attachment-only retrieval; сохранить prompt lookup и card/document retrieval.
4. Удалить `attachments` из CardJSON projection; убрать недостижимый Go handler `aiProcessAttachment` и attachment-only validation.
5. Удалить/переписать только сценарии несуществующего attachment API; не удалять независимые AI/RAG assertions.
6. Выполнить штатную генерацию SQLC; generated Go вручную не редактировать.

**Проверка блока:** `task generate` из корня; затем `go test ./internal/httpapi -count=1` из `backend/`.
**Expected:** SQLC успешно генерирует store; полный пакет HTTP API проходит.

## Task 3: Сохранить DOCX/NER для импорта без attachment provenance

**Файлы:** `ai/app/api/document.py`, `ai/app/domain/contracts.py`, `ai/app/domain/provenance.py`, `ai/app/pipelines/document.py`, `ai/tests/test_document_processing.py`, внутренний AI OpenAPI из FastAPI/Pydantic.

**Шаги (TDD):**
1. Сначала обновить тесты: `import_file_id` входит в provenance и chunk IDs обработки DOCX; `attachment_id` и обязательный `research_card_id` не являются контрактом.
2. Запустить целевые тесты до реализации.

**Команда RED:** `python -m pytest tests/test_document_processing.py -q` из `ai/`.
**Expected:** новые assertions падают на старом attachment provenance/контракте.

3. Обновить request/response pipeline на `import_file_id`; сохранить hash validation, extraction, chunking, NER, лимиты и ошибочные ответы.
4. Удалить `attachment_id` из generic RAG `source_references`, сохранив поддерживаемую provenance карточек/сгенерированных документов. Не включать `import_file_id` в RAG source allowlist и не добавлять импортные vectors в `document_embeddings`.

**Проверка блока:** `python -m pytest tests/test_document_processing.py -q` и `python -m pytest -q` из `ai/`.
**Expected:** целевые тесты и весь AI suite проходят.

## Task 4: Удалить остатки типа вложений и актуализировать точку входа

**Файлы:** `frontend/src/main.tsx`, `frontend/src/styles.css` (только если attachment-only правила больше не используются), `backend/openapi.yaml`, `docs/PROJECT.md`, `docs/ROADMAP.md`, `docs/ROADMAP_ACCEPTANCE.md`; другие поддерживаемые документы — только при подтверждённом устаревшем утверждении.

**Шаги:**
1. Удалить `attachments` из типа карточки и только attachment-specific отображение/стили; сохранить DOCX import и AI card/document источники.
2. Удалить пользовательский attachment contract из Go OpenAPI; внутренний NER контракт описать через AI OpenAPI, не добавлять его в Go API.
3. Обновить карту проекта: миграции `0001`–`0003`, реальные upload/import поверхности, команды проверок и границы AI retrieval. Удалить из `docs/PROJECT.md` явно неактивный альтернативный раздел «Справочная проектная модель данных», не используемый приложением и исключённый из roadmap.
4. Исправить противоречие в roadmap о scope схемы и устаревшие известные ошибки attachment endpoint. Добавить milestone 1 по чистой схеме как unchecked в `ROADMAP.md` и добавить его критерии/пустые поля результата в `ROADMAP_ACCEPTANCE.md`; явно указать, что переписанные миграции предназначены только для чистой БД и не обновляют версию 5.
5. Сохранить незавершённые roadmap-функции; Task 5 отметит новую веху выполненной только после регрессии и внесёт реальные результаты в оба roadmap-документа.
6. Проверить сопровождаемую документацию на устаревшие названия таблиц/маршрутов. Не удалять пользовательские/private QA файлы, HTTP `Content-Disposition` и поддержку импорта DOCX.
**Проверка блока:** `bun run check && bun run build` из `frontend/`; вручную сверить ссылки/команды/миграции в обновлённых документах с текущей структурой и регистрацией маршрутов.
**Expected:** frontend type-check/build проходят; документы описывают только активную схему и API.

## Task 5: Финальная регрессия и завершение вехи

**Область:** все изменённые модули; интеграции только на изолированной чистой PostgreSQL/pgvector.

**Шаги:**
1. Повторно применить `0001`–`0003` с нуля и выполнить schema shape/FK/vector compatibility tests.
2. Выполнить полный набор тестов, integration acceptance, build и доступный Go lint.
3. При сбоях отделить независимые существующие причины; не скрывать их и не расширять scope.
4. После успешных проверок отметить выполненной только новую веху чистой схемы в `docs/ROADMAP.md` и `docs/ROADMAP_ACCEPTANCE.md`, указав фактические команды/результаты.

**Проверка блока:** `task test`; `task test:backend:integration`; `task build`; `golangci-lint run` из `backend/`, если доступен.
**Expected:** все команды проходят; миграции и integration tests используют только временную БД; пользовательская БД не затронута.

**Приёмка:** чистая миграционная история соответствует утверждённой схеме; импорт/NER, document generation, card/document AI retrieval и прочая регрессия проходят; документация однозначно объясняет ограничения для существующей БД версии 5.
