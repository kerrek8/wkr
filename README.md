# ИС ВНИРО — Система систематизации и хранения данных о НИР

Нативное десктопное приложение для Windows 10+ (C# / .NET 10, WPF, Entity Framework Core, PostgreSQL, DocumentFormat.OpenXml, ClosedXML) для учёта ихтиопатологических, химических и радиологических исследований, генерации протоколов Word и пакетного импорта архивов «Приложения А».

---

## 1. Требования

* **Для запуска готовой сборки (`publish/win-x64`):** Windows 10+ (x64) и доступ к серверу **PostgreSQL**. Установленный .NET на ПК пользователя **не требуется** (сборка `Self-Contained`).
* **Для сборки из исходников и тестов:** [.NET 10 SDK](https://dotnet.microsoft.com/) и PostgreSQL 14+ (локально или в Docker).

---

## 2. Быстрое развёртывание БД (PostgreSQL)

### Вариант А: Через Docker (за 10 секунд)
```powershell
docker run -d --name vniro-postgres `
  -e POSTGRES_DB=vniro_research `
  -e POSTGRES_USER=postgres `
  -e POSTGRES_PASSWORD=postgres `
  -p 5432:5432 postgres:16
```

### Вариант Б: Свой сервер PostgreSQL
Создайте пустую базу данных `vniro_research` и укажите строку подключения в файле `appsettings.json` (рядом с `VniroResearch.UI.exe` или в `src/VniroResearch.UI/appsettings.json`):
```json
{
  "ConnectionStrings": {
    "DefaultConnection": "Host=localhost;Port=5432;Database=vniro_research;Username=postgres;Password=postgres"
  }
}
```
> При первом запуске приложение **само применит миграцию** `InitialCreate` и заполнит базовые справочники и тестовых пользователей (`SeedData`).

---

## 3. Запуск приложения

* **Готовый `.exe`:** запустите `publish\win-x64\VniroResearch.UI.exe`
* **Из исходников:**
  ```powershell
  dotnet run --project src/VniroResearch.UI/VniroResearch.UI.csproj
  ```
* **Пересборка автономного `.exe`:**
  ```powershell
  dotnet publish src/VniroResearch.UI/VniroResearch.UI.csproj -c Release -r win-x64 --self-contained true -p:PublishSingleFile=true -o publish/win-x64
  ```

---

## 4. Тестовые учётные записи

| Логин | Пароль | Роль | Доступ |
| :--- | :--- | :--- | :--- |
| `admin` | `admin123` | Администратор | Полный доступ + вкладка «Администрирование» (пользователи, аудит) |
| `head` | `head123` | Заведующий лабораторией | Поиск, карточки, утверждение / возврат на доработку |
| `researcher` | `researcher123` | Исследователь | Поиск, создание черновиков, отправка на проверку, генерация Word |

---

## 5. Тестирование

### Автоматические тесты (xUnit)
```powershell
dotnet test VniroResearch.slnx
```
*(Покрывают доменные сущности, 4НФ-контекст и мягкое удаление, BCrypt-хеширование, SeedData, авторизацию и аудит, жизненный цикл карточки, вложения до 20 МБ, генерацию протокола `.docx`, пакетный импорт «Приложения А», поиск/аналитику/Excel и ViewModels).*

### Чек-лист ручной проверки MVP
1. **Авторизация:** войдите под `researcher` / `researcher123`.
2. **Карточка НИР:** перейдите в «Карточка НИР», выберите водоём (`р. Иртыш`), вид рыбы (`Плотва`), паразита (`Trichodina sp.`), заполните название и нажмите **«Сохранить черновик»**.
3. **Вложения и Word:** прикрепите файл (до 20 МБ) и нажмите **«Сформировать протокол Word»** — проверьте созданный `.docx`.
4. **Пакетный импорт:** откройте «Импорт архивов», выберите любой файл «Приложения А» (`.docx`), проверьте предпросмотр и нажмите **«Загрузить в БД»**.
5. **Поиск и Excel:** на вкладке «Поиск и реестр» отфильтруйте по рыбе/водоёму/году и нажмите **«В Excel»** (`.xlsx`).
6. **Администрирование:** перезапустите приложение под `admin` / `admin123` и проверьте журнал аудита на вкладке «Администрирование».
