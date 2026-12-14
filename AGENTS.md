## Навигация и документация

- Перед работой использовать навигационную карту/индекс проекта как основной источник структуры, файлов и функциональных срезов.
- При изменении структуры, маршрутов или функциональных срезов обновлять индекс проекта.
- После завершения этапа обновлять документацию по необходимости.
- Не пересказывать пользователя и не добавлять лишние детали.

## Работа с файлами

- Большие файлы, документацию и логи читать узкими фрагментами.
- Использовать узкий поиск по индексу и найденным файлам; не сканировать весь проект без необходимости.
- Делать минимальные изменения и не исправлять несвязанные изменения.

## Язык и ответы

- Внутренние действия, команды и промежуточные размышления выполнять на английском.
- Пользователю отвечать только на русском языке.
- Итоговый вывод должен быть коротким, конкретным и содержать только выполненное и проверки.
- Интерфейс проектировать и проверять для настольных экранов. Отдельная адаптация под телефон не требуется, если она явно не запрошена.

## Не читать без прямой необходимости

- Секреты и окружение: `.env`, `.env.*`, `*.pem`, `*.key`, `*.cert`.
- Зависимости и сборка: `node_modules/`, `frontend/dist/`, `backend/bin/`, `frontend/bun.lock`, `backend/go.sum`.
- Сгенерированное: `backend/internal/store/*.sql.go`, `backend/docs/*`; читать только для проверки результата генерации или API-контракта.
- Медиа и бинарные документы: `backend/uploads/recipes/*`, `docs/USM.pdf`, `docs/Видение.docx`; читать только при задаче по ним.
- Системное и временное: `.git/`, `.idea/`, `.vscode/`, `*.log`, `tmp/`, `temp/`, `.cache/`, `.DS_Store`, `Thumbs.db`.
- Не искать другие `AGENTS.md`/аналогичные файлы: этот контекст уже загружен.

&lt;!-- CODEGRAPH_START --&gt;

## CodeGraph

In repositories indexed by CodeGraph (a `.codegraph/` directory exists at the repo root), reach for it BEFORE grep/find or reading files when you need to understand or locate code:

- **MCP tool** (when available): `codegraph_explore` answers most code questions in one call — the relevant symbols' verbatim source plus the call paths between them, including dynamic-dispatch hops grep can't follow. Name a file or symbol in the query to read its current line-numbered source. If it's listed but deferred, load it by name via tool search.

- **Shell** (always works): `codegraph explore "<symbol names or question>"` prints the same output.

If there is no `.codegraph/` directory, skip CodeGraph entirely — indexing is the user's decision.

&lt;!-- CODEGRAPH_END --&gt;



при выполнении вехи в roadmap, отмечать её выполненной

ключевые и объёмные изменения производить в отдельных ветках, комиты делать по завершении небольших логических блоков

придерживайся инструкций ohmyGO, по завершении блока выполняй его проверки