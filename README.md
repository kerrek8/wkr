# Web-MVP ВНИРО

Веб-система филиала ВНИРО для ведения исследований, проб и результатов, согласования карточек, работы с DOCX и поиска по архиву. Сейчас приложение работает на модели карточек НИР; переход на модель исследований и единого реестра документов запланирован.

React-клиент обращается к Go API, которое работает с PostgreSQL 16 и pgvector. Внутренний Python-сервис выполняет AI-операции по явному запросу. Локальный Compose публикует SPA и Go API только на `127.0.0.1`; PostgreSQL и Python доступны только внутри сети Compose.

## Локальный запуск

Нужны Docker и Docker Compose. Из корня проекта:

```bash
cp .env.example .env
# В .env установите COOKIE_SECURE=false для локального HTTP.
# Задайте POSTGRES_PASSWORD и тот же пароль в DATABASE_URL (хост БД — postgres).
# Обязательно задайте BOOTSTRAP_ADMIN_PASSWORD (12–72 байта) в .env.
docker compose -p vniro-local up --build -d
docker compose -p vniro-local ps -a
curl -fsS http://127.0.0.1:8081/readyz
```

Откройте `http://127.0.0.1:8082` и войдите как `admin` с паролем из `BOOTSTRAP_ADMIN_PASSWORD`. При пустой таблице пользователей Compose создаёт этого администратора при запуске после миграций; на существующих данных пароль не меняется. Пароль оставьте в `.env`, чтобы повторные запуски проходили без ручной настройки. При ошибке запуска проверьте `docker compose -p vniro-local logs migrate bootstrap-admin api`.

Если порты 8081 или 8082 заняты, задайте в `.env` свободные `API_PORT` и `FRONTEND_PORT` (например, 18081 и 18082); проверку `/readyz` и адрес браузера выполняйте на тех же портах. Остановить только этот стенд, сохранив данные:

```bash
docker compose -p vniro-local down
```


### Полный сброс локального Compose-проекта

Удалит контейнеры, сеть, volumes (включая БД, резервные копии и кэш моделей) и локально собранные образы проекта `vniro-local`:

```bash
docker compose -p vniro-local down --volumes --remove-orphans --rmi local
```

Это необратимо удаляет данные проекта `vniro-local`. Выполняйте только для собственного локального стенда; не убирайте `-p vniro-local` и не используйте команду для других Compose-проектов.
[Документация проекта](docs/PROJECT.md) · [План исправлений и развития](docs/ROADMAP.md)
