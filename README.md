# Web-MVP ВНИРО

Веб-система филиала ВНИРО для ведения исследований, проб и результатов, согласования карточек, работы с DOCX и поиска по архиву. Сейчас приложение работает на модели карточек НИР; переход на модель исследований и единого реестра документов запланирован.

React-клиент обращается к Go API, которое работает с PostgreSQL 16 и pgvector. Внутренний Python-сервис выполняет AI-операции по явному запросу. На VPS внешний трафик принимает Nginx по HTTPS.

## Локальный запуск

Нужны Docker и Docker Compose. Из корня проекта:

```bash
cp .env.example .env
# В .env установите COOKIE_SECURE=false для локального HTTP.
# Задайте POSTGRES_PASSWORD и тот же пароль в DATABASE_URL (хост БД — postgres).
# Обязательно задайте BOOTSTRAP_ADMIN_PASSWORD (12–72 байта) в .env.
docker compose -p wkr-clean up --build -d
docker compose -p wkr-clean ps -a
curl -fsS http://127.0.0.1:8081/readyz
```

Откройте `http://127.0.0.1:8082` и войдите как `admin` с паролем из `BOOTSTRAP_ADMIN_PASSWORD`. При пустой таблице пользователей Compose создаёт этого администратора при запуске после миграций; на существующих данных пароль не меняется. Пароль оставьте в `.env`, чтобы повторные запуски проходили без ручной настройки. При ошибке запуска проверьте `docker compose -p wkr-clean logs migrate bootstrap-admin api`.


### Полный сброс локального Compose-проекта

Удалит контейнеры, сеть, volumes (включая БД, резервные копии и кэш моделей) и локально собранные образы проекта `wkr-clean`:

```bash
docker compose -p wkr-clean down --volumes --remove-orphans --rmi local
```

Это необратимо удаляет данные `wkr-clean`. Не убирайте `-p wkr-clean`: обычный `docker compose down` обращается к другому проекту и его volume.
[Документация проекта](docs/PROJECT.md) · [План исправлений и развития](docs/ROADMAP.md)
