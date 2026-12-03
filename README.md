# Стоматологическая клиника «Улыбка»
Клиент-серверное веб-приложение: Go 1.22, net/http, PostgreSQL, HTML/CSS/JavaScript. 10 таблиц. Онлайн-запись на 30-минутную консультацию; длительность услуг справочная, перенос сохраняет исходный интервал. Часовой пояс Europe/Samara.
## Запуск
Создайте новую базу данных (schema.sql удаляет существующие таблицы):
```
psql -U postgres -c "CREATE DATABASE dental"
psql -v ON_ERROR_STOP=1 -U postgres -d dental -f migrations/schema.sql
go mod tidy
export JWT_SECRET=$(openssl rand -hex 32)
go run ./cmd/server
```
Windows PowerShell: `$env:JWT_SECRET = [guid]::NewGuid().ToString("N") + [guid]::NewGuid().ToString("N")`.
Откройте http://localhost:8080. Настройки DATABASE_URL, PORT, JWT_SECRET (обязателен, минимум 32 байта); COOKIE_SECURE=true для HTTPS.
## Учётные записи
Пароль тестовых пользователей password123: admin@clinic.ru, petrov@clinic.ru, volkova@clinic.ru, kuznetsov@clinic.ru, ivanov@mail.ru, sidorova@mail.ru.
## Функции
Пациент: регистрация, вход, запись, перенос, отмена, зубная формула и история.
Врач: свои приёмы, карта, изменение зубов, завершение.
Администратор: врачи, графики, услуги, расписание с кнопкой обновления.
Исторический статус no_show сохраняется, автоматическое выставление неявки отсутствует.
## Целостность
EXCLUDE GiST для врача и пациента, проверка рабочего графика, транзакции, доступ к медданным по принадлежности, JWT, bcrypt, CSRF.
## Тесты
go test ./...; go vet ./...; node --check web/app.js. CI: HTTP smoke tests и Playwright с отдельной PostgreSQL.
Используйте новую БД. Не запускайте schema.sql на существующей базе с нужными данными. При переходе со старой версии сохраните резервную копию и отдельно согласуйте удаление таблиц reviews и schedule_events.
