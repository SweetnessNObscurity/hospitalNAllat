# Информационная система «Больница»

Микросервисная система управления больницей: отделения, палаты, врачи, пациенты, приёмы, медицинские карты, лекарства и назначения.

## Архитектура

Система состоит из 11 микросервисов, реализующих паттерн **Database-per-service** (каждый сервис владеет своей базой данных SQLite). Внешние ключи заменены на gRPC-проверки целостности между сервисами.

- **API Gateway** (:3000) — единая точка входа, маршрутизация HTTP → gRPC, агрегация данных.
- **Auth** (:50051) — регистрация, логин, выпуск и валидация токенов.
- **Departments** (:50052) — отделения.
- **Doctors** (:50053) — врачи.
- **Wards** (:50054) — палаты.
- **Patients** (:50055) — пациенты.
- **Appointments** (:50056) — приёмы.
- **MedCards** (:50057) — медицинские карты.
- **Medications** (:50058) — справочник лекарств.
- **Prescriptions** (:50059) — назначения.
- **Email** (:50060) — почтовые уведомления (best-effort).

## Диаграмма системы

```mermaid
flowchart TB
    Browser["Браузер / клиент"]
    Gateway["API Gateway :3000"]
    
    Browser -->|"HTTP/JSON"| Gateway
    
    Gateway -->|"gRPC"| Auth
    Gateway -->|"gRPC"| Departments
    Gateway -->|"gRPC"| Doctors
    Gateway -->|"gRPC"| Wards
    Gateway -->|"gRPC"| Patients
    Gateway -->|"gRPC"| Appointments
    Gateway -->|"gRPC"| MedCards
    Gateway -->|"gRPC"| Medications
    Gateway -->|"gRPC"| Prescriptions
    
    subgraph Auth["Auth :50051"]
        AuthDB[("auth.db")]
    end
    Auth --> AuthDB
    
    subgraph Departments["Departments :50052"]
        DepDB[("departments.db")]
    end
    Departments --> DepDB
    
    subgraph Doctors["Doctors :50053"]
        DocDB[("doctors.db")]
    end
    Doctors --> DocDB
    
    subgraph Wards["Wards :50054"]
        WardDB[("wards.db")]
    end
    Wards --> WardDB
    
    subgraph Patients["Patients :50055"]
        PatDB[("patients.db")]
    end
    Patients --> PatDB
    
    subgraph Appointments["Appointments :50056"]
        AppDB[("appointments.db")]
    end
    Appointments --> AppDB
    
    subgraph MedCards["MedCards :50057"]
        CardDB[("medcards.db")]
    end
    MedCards --> CardDB
    
    subgraph Medications["Medications :50058"]
        MedDB[("medications.db")]
    end
    Medications --> MedDB
    
    subgraph Prescriptions["Prescriptions :50059"]
        PrescDB[("prescriptions.db")]
    end
    Prescriptions --> PrescDB
    
    subgraph Email["Email :50060"]
        EmailDB[("email.db")]
        MailHog["MailHog :587"]
    end
    Email --> EmailDB
    Email -->|"SMTP"| MailHog
    
    Doctors -->|"gRPC: GetDepartment"| Departments
    Wards -->|"gRPC: GetDepartment"| Departments
    Patients -->|"gRPC: GetWard"| Wards
    Appointments -->|"gRPC: GetPatient"| Patients
    Appointments -->|"gRPC: GetDoctor"| Doctors
    Appointments -->|"gRPC: SendEmail"| Email
    MedCards -->|"gRPC: GetPatient"| Patients
    Prescriptions -->|"gRPC: GetAppointment"| Appointments
    Prescriptions -->|"gRPC: GetMedication"| Medications
    Prescriptions -->|"gRPC: GetMedCard"| MedCards
```

## Запуск

### Требования
- Go 1.21+
- protoc и плагины (`protoc-gen-go`, `protoc-gen-go-grpc`)
- MailHog (опционально, для тестирования уведомлений)

### Генерация proto-кода
Для каждого сервиса выполняется кодогенерация. Пример для одного:
```bash
protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative proto/authpb/auth.proto
```

### Запуск сервисов
Сервисы запускаются независимо. Например:
```bash
go run ./cmd/auth
go run ./cmd/gateway
```
*(Полные скрипты сборки и запуска `build-all.ps1` / `start-all.ps1` прилагаются в корне репозитория).*

### MailHog
```bash
./MailHog.exe -smtp-bind-addr :587
```
Веб-интерфейс для просмотра писем: http://localhost:8025

## API

### Аутентификация
- `POST /register` — регистрация (`name`, `password`)
- `POST /login` — логин (`name`, `password`) → возвращает токен

### CRUD операции
Все сущности поддерживают стандартные CRUD-операции:
- `GET /{entity}` — список
- `GET /{entity}/:id` — получение по ID
- `POST /{entity}` — создание (требует токен)
- `PUT /{entity}/:id` — обновление (требует токен)
- `DELETE /{entity}/:id` — удаление (требует токен)

Сущности: `departments`, `doctors`, `wards`, `patients`, `appointments`, `medcards`, `medications`, `prescriptions`.

### Составные эндпоинты (Агрегация)
- `GET /prescriptions/:id/full` — полная информация о назначении (агрегация 4 таблиц: prescription, appointment, medication, medcard).
- `GET /reports/wards-occupancy` — отчёт по занятости палат (агрегация Wards + Patients).

### Примеры запросов
Готовые сценарии для REST Client в VS Code находятся в файле `api.http`.

## Сценарии использования

1. **Администратор** — ведение структуры больницы (создание отделений, врачей, палат).
2. **Регистратор** — приём пациента, размещение в палате, создание медкарты.
3. **Врач** — ведение приёма, назначение лекарств, просмотр истории болезни.
4. **Заведующий** — отчётность и контроль (занятость палат, нагрузка врачей).
5. **Провизор** — управление справочником лекарств, проверка назначений.

## Протоколы и безопасность

- **HTTP/1.1 + JSON** — внешний контур (клиент ↔ Gateway).
- **HTTP/2 + gRPC** — внутренний контур (между сервисами). Контракты проверяются компилятором.
- **SMTP** — отправка почты (Email Service → MailHog).
- **Пароли** хэшируются алгоритмом bcrypt.
- **Токены** хранятся в RAM со sliding expiration (15 минут).
- **Целостность данных** обеспечивается проверкой ссылок через gRPC (вместо внешних ключей БД).
- **Best-effort уведомления**: падение почтового сервиса не блокирует создание приёма.

## Структура проекта

```text
hospital/
├── cmd/                    # Точки входа (11 микросервисов)
├── proto/                  # Proto-контракты и сгенерированный код
├── api.http                # Сценарии тестирования (REST Client)
├── build-all.ps1           # Скрипт сборки
├── start-all.ps1           # Скрипт запуска
├── stop-all.ps1            # Скрипт остановки
└── README.md
```