# Архитектурная схема системы: UML-диаграмма развертывания с элементами компонентной диаграммы

**Проект:** Информационная система систематизации и хранения данных о научно-исследовательских работах филиала ФГБНУ «ВНИРО»  
**Назначение:** Отражение физического размещения программных артефактов, узлов сети и внутренней компонентной архитектуры клиентского Windows-приложения (Clean Architecture + EF Core с переключаемым провайдером БД).

---

## 1. Описание узлов и компонентов

### Узел 1: Рабочая станция сотрудника (`«device» Workstation : Windows 10+`)
Физический офисный ПК лаборанта или заведующего лабораторией.
* **Среда выполнения (`«executionEnvironment»`):** `.NET 8/9 Self-Contained Runtime` (встроен в исполняемый файл, не требует отдельной установки).
* **Артефакт (`«artifact»`):** `VniroResearchSystem.exe` — автономное нативное приложение, состоящее из следующих логических компонентов (`«component»`):
  1. **`UI Presentation (WPF / MVVM)`** — экранные формы (Карточка НИР, Поиск, Дашборд, Импорт, Справочники, Вход), ViewModels (`CommunityToolkit.Mvvm`).
  2. **`Application Services`** — бизнес-логика, валидация, проверка дубликатов, управление статусной моделью (*Черновик → На проверке → Утверждено → Архив*).
  3. **`Auth & Audit Module`** — аутентификация (проверка `bcrypt/argon2`), разграничение ролей и запись событий в журнал аудита.
  4. **`DocxEngine (DocumentFormat.OpenXml)`** — генератор документов Word (Протокол исследований, Приложение А) по версионированным шаблонам + парсер пакетного импорта архивных `.docx`.
  5. **`Analytics & Export (ClosedXML)`** — агрегация сводок, построение графиков и экспорт в `.xlsx` / `.csv`.
  6. **`Data Access Layer (EF Core)`** — слой репозиториев с переключением провайдера (`Npgsql / SqlClient` или `SQLite`).
* **Резервный/локальный артефакт (`«artifact»`):** `vniro_local.db (SQLite)` — локальный файл БД на диске, используемый при переключении провайдера в автономный режим.

### Узел 2: Локальная файловая система (`«device» Local File System`)
* Хранилище входных архивных `.docx` для пакетного импорта и выходных сгенерированных отчетов/протоколов Word и Excel для пользователя.

### Узел 3: Сервер БД филиала (`«device» Database Server : LAN`)
Выделенный сервер в локальной сети филиала ВНИРО.
* **Среда выполнения (`«executionEnvironment»`):** `Docker Container` (или нативная служба ОС Linux/Windows).
* **Компонент / СУБД (`«database»`):** `PostgreSQL / MS SQL Server` — хранит таблицы схемы 4НФ, справочники, вложения (`Attachments` BLOB), шаблоны (`DocumentTemplates`) и журнал аудита (`AuditLogs`).

### Каналы связи (Communication Paths)
* `Рабочая станция` ↔ `Сервер БД`: протокол **TCP/IP (TLS/SSL)**, обмен параметризованными SQL-запросами через драйвер БД (`5432/TCP` для PostgreSQL).
* `Клиентское приложение` ↔ `Локальная ФС`: **File I/O** (чтение/запись `.docx`, `.xlsx`, `.csv`).

---

## 2. Готовый код для генерации UML-диаграммы (PlantUML)

Скопируйте этот блок целиком и вставьте на сайт **[plantuml.com/plantuml/uml](https://www.plantuml.com/plantuml/uml/)** или **[planttext.com](https://www.planttext.com/)** — вы получите готовую строгую UML-диаграмму развертывания с компонентами:

```plantuml
@startuml
title Диаграмма развертывания с элементами компонентной диаграммы (ИС ВНИРО)

skinparam componentStyle uml2
skinparam linetype ortho

node "Рабочая станция сотрудника\n<<device>>\nWindows 10+" as ClientPC {
    node ".NET 8/9 Self-Contained\n<<executionEnvironment>>" as DotNetEnv {
        artifact "VniroResearchSystem.exe" as AppExe {
            component "UI Presentation\n(WPF / MVVM)" as UI
            component "Application Services\n(Валидация, Статусы)" as AppLogic
            component "Auth & Audit\n(Роли, Логи)" as Auth
            component "DocxEngine\n(OpenXML: Генератор + Импорт)" as Docx
            component "Analytics & Export\n(Сводки, Excel/CSV)" as Export
            component "Data Access Layer\n(EF Core + Репозитории)" as DAL

            UI --> AppLogic
            UI --> Auth
            UI --> Export
            AppLogic --> Docx
            AppLogic --> DAL
            Auth --> DAL
            Docx --> DAL
            Export --> DAL
        }
    }

    database "Локальная БД (опционально)\n<<artifact>> SQLite (vniro_local.db)" as LocalSQLite
    DAL ..> LocalSQLite : "SQLite Provider\n(автономный режим)"
}

folder "Локальная файловая система\n(Документы пользователя)" as LocalFS {
    artifact "Архив отчётов (.docx)" as InputDocs
    artifact "Сформированные\nпротоколы и сводки\n(.docx, .xlsx, .csv)" as OutputDocs
}

node "Сервер базы данных филиала\n<<device>>\nЛокальная сеть (LAN)" as DBServer {
    node "Docker Container / OS Service\n<<executionEnvironment>>" as DockerEnv {
        database "PostgreSQL / MS SQL Server\n<<database>>" as RemoteDB {
            component "Таблицы 4НФ\n(Исследования, Пробы, Показатели)" as Tables4NF
            component "Хранилище файлов\n(Attachments BLOB, Шаблоны)" as BlobStore
            component "Учетные записи и аудит\n(Users, Roles, AuditLogs)" as AuditStore
        }
    }
}

DAL <--> RemoteDB : "TCP/IP (TLS/SSL)\nNpgsql / SqlClient\n(Основной режим)"
Docx <-- InputDocs : "File I/O\n(Пакетный импорт)"
Docx --> OutputDocs : "File I/O\n(Генерация .docx)"
Export --> OutputDocs : "File I/O\n(Экспорт .xlsx/.csv)"

@enduml
```