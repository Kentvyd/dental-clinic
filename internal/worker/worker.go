// Package worker содержит фоновую горутину клиники (по мотивам ЛР 6).
package worker

import (
	"context"
	"log"
	"time"

	"dental-clinic/internal/ws"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run раз в every переводит пропущенные записи в «неявка» и пишет в лог напоминания о завтрашних приёмах.
func Run(ctx context.Context, db *pgxpool.Pool, hub *ws.Hub, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			markNoShow(ctx, db, hub)
			remind(ctx, db, every)
		}
	}
}

// markNoShow ставит статус «неявка» записям, которые закончились час назад и остались запланированными.
func markNoShow(ctx context.Context, db *pgxpool.Pool, hub *ws.Hub) {
	rows, err := db.Query(ctx, `WITH changed AS (
		UPDATE appointments SET status='no_show'
		WHERE status='scheduled' AND ends_at < now() - interval '1 hour'
		RETURNING id, starts_at, patient_id, doctor_id
	), logged AS (
		INSERT INTO schedule_events (event_type, appointment_id, message, starts_at)
		SELECT 'no_show', id, 'Пациент не явился', starts_at FROM changed
		RETURNING appointment_id, created_at
	)
	SELECT c.id, c.starts_at, l.created_at, pu.full_name, du.full_name
	FROM changed c JOIN logged l ON l.appointment_id=c.id
	JOIN patients p ON p.id=c.patient_id JOIN users pu ON pu.id=p.user_id
	JOIN doctors d ON d.id=c.doctor_id JOIN users du ON du.id=d.user_id`)
	if err != nil {
		log.Printf("worker: ошибка неявок: %v", err)
		return
	}
	defer rows.Close()
	var events []ws.Event
	for rows.Next() {
		e := ws.Event{Type: "no_show", Message: "Пациент не явился"}
		if err := rows.Scan(&e.AppointmentID, &e.StartsAt, &e.At, &e.Patient, &e.Doctor); err != nil {
			log.Printf("worker: ошибка чтения события: %v", err)
			return
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		log.Printf("worker: ошибка неявок: %v", err)
		return
	}
	for _, e := range events {
		hub.Broadcast(e)
	}
}

// remind выбирает записи, которые начнутся примерно через сутки, и пишет напоминание в лог.
func remind(ctx context.Context, db *pgxpool.Pool, every time.Duration) {
	rows, err := db.Query(ctx, `SELECT u.full_name, a.starts_at
		FROM appointments a
		JOIN patients p ON p.id = a.patient_id
		JOIN users u ON u.id = p.user_id
		WHERE a.status='scheduled'
		  AND a.starts_at >= now() + interval '24 hours' - make_interval(secs => $1)
		  AND a.starts_at <  now() + interval '24 hours'`, every.Seconds())
	if err != nil {
		log.Printf("worker: ошибка напоминаний: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var at time.Time
		if rows.Scan(&name, &at) == nil {
			log.Printf("worker: напоминание — %s, приём %s", name, at.Format("02.01.2006 15:04"))
		}
	}
}
