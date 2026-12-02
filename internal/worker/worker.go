// Package worker содержит фоновую горутину клиники (по мотивам ЛР 6).
package worker

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Run раз в every переводит пропущенные записи в «неявка» и пишет в лог напоминания о завтрашних приёмах.
func Run(ctx context.Context, db *pgxpool.Pool, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			markNoShow(ctx, db)
			remind(ctx, db, every)
		}
	}
}

// markNoShow ставит статус «неявка» записям, которые закончились час назад и остались запланированными.
func markNoShow(ctx context.Context, db *pgxpool.Pool) {
	tag, err := db.Exec(ctx, `UPDATE appointments SET status='no_show'
		WHERE status='scheduled' AND ends_at < now() - interval '1 hour'`)
	if err != nil {
		log.Printf("worker: ошибка неявок: %v", err)
		return
	}
	if n := tag.RowsAffected(); n > 0 {
		log.Printf("worker: отмечено неявок: %d", n)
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
