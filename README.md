# Веб-приложение для стоматологической клиники (черновик курсовой)

Клиент-серверное приложение: сервер на Go (`net/http`), база PostgreSQL, клиент на HTML/CSS/JS, зубная формула в HTML-таблице (нумерация FDI).

## Запуск
1. Создайте базу и загрузите схему с тестовыми данными:
   ```
   psql -U postgres -c "CREATE DATABASE dental"
   psql -U postgres -d dental -f migrations/schema.sql
   ```
2. Установите зависимости и запустите сервер из корня проекта:
   ```
   go mod tidy
   go run ./cmd/server
   ```
   По умолчанию: `DATABASE_URL=postgres://postgres:postgres@localhost:5432/dental`, `PORT=8080`, `JWT_SECRET=dev-secret-change-me`.
3. Откройте http://localhost:8080
4. Тесты: `go test ./...`

## Тестовые пользователи (пароль `password123`)
| Роль | Email |
|---|---|
| Администратор | admin@clinic.ru |
| Врач | petrov@clinic.ru, volkova@clinic.ru, kuznetsov@clinic.ru |
| Пациент | ivanov@mail.ru (есть история зубов), sidorova@mail.ru |

## Структура
```
cmd/server/main.go        точка входа, маршруты, graceful shutdown
internal/auth/            bcrypt, JWT в HttpOnly-cookie, роли, CSRF, логирование
internal/handlers/        REST API: вход, врачи, слоты, записи, зубная формула, отзывы, статистика
internal/worker/          горутина: «неявка» и напоминания
migrations/schema.sql     схема БД и тестовые данные
web/                      клиент (index.html, app.js, style.css)
```

## Связь с лабораторными
- ЛР 6 — фоновая горутина (`internal/worker`)
- ЛР 7 — `net/http`, маршруты, middleware логирования, graceful shutdown, веб-сокеты (`internal/ws`)
- ЛР 8 — REST API, PostgreSQL, валидация, пагинация (`limit`, `offset`), централизованные ошибки, unit-тесты
- ЛР 10 — JWT, роли, защита от CSRF, сессии

## API
| Метод и путь | Доступ |
|---|---|
| POST /api/register, /api/login, /api/logout; GET /api/me | все / вошедшие |
| GET /api/specializations, /api/services, /api/doctors?specialization_id= | все |
| GET /api/doctors/{id}/slots?date=ГГГГ-ММ-ДД, /api/doctors/{id}/reviews | все |
| POST /api/appointments; GET /api/appointments/my?limit=&offset= | пациент |
| POST /api/appointments/{id}/cancel, /reschedule | пациент (свои), админ |
| GET /api/appointments/day?date=; POST /api/appointments/{id}/record | врач |
| GET /api/patients/{id}/teeth, .../teeth/{n}/history | пациент (свои), врач, админ |
| PUT /api/patients/{id}/teeth/{n} | врач |
| POST /api/reviews | пациент (только после завершённого приёма) |
| POST /api/reviews/{id}/hide; GET /api/admin/stats, /api/admin/appointments | админ |
| POST, PUT, DELETE /api/admin/doctors; GET, PUT /api/admin/doctors/{id}/schedule | админ |
| POST, PUT, DELETE /api/admin/services | админ |
| GET /api/admin/events (журнал событий) | админ |
| GET /api/ws (веб-сокет, события расписания) | админ |

## Запуск после обновления
Если база уже создана раньше, выполните миграции `migrations/002_schedule_events.sql` и `migrations/003_event_starts_at.sql` (журнал событий расписания). Для новой базы достаточно `schema.sql`. В существующей базе сначала заполните отсутствующие даты рождения и пол пациентов реальными данными, затем выполните `migrations/004_patient_required.sql`. Если есть NULL, миграция завершится ошибкой без изменений. Не запускайте schema.sql на базе с нужными данными: он удаляет старые таблицы.

После добавления веб-сокетов один раз выполните `go mod tidy` (подтянется github.com/gorilla/websocket).
