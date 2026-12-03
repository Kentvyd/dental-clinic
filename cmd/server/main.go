// Команда server запускает веб-приложение стоматологической клиники.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"dental-clinic/internal/auth"
	"dental-clinic/internal/handlers"
	"dental-clinic/internal/worker"
	"dental-clinic/internal/ws"

	"github.com/jackc/pgx/v5/pgxpool"
)

// env читает переменную окружения или возвращает значение по умолчанию.
func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// main подключается к БД, регистрирует маршруты и запускает сервер с корректным завершением.
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	zone, err := time.LoadLocation("Europe/Samara")
	if err != nil {
		log.Fatal(err)
	}
	time.Local = zone // Единый часовой пояс клиники.
	key := os.Getenv("JWT_SECRET")
	if len(key) < 32 {
		log.Fatal("JWT_SECRET должен содержать не менее 32 байт случайных данных")
	}
	auth.Init(key)
	auth.SetSecureCookies(os.Getenv("COOKIE_SECURE") == "true")
	pool, err := pgxpool.New(ctx, env("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/dental"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("нет связи с базой данных: %v", err)
	}

	h := &handlers.Handler{DB: pool, Hub: ws.NewHub()}
	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/register", h.Register)
	mux.HandleFunc("POST /api/login", h.Login)
	mux.Handle("POST /api/logout", auth.Protect(h.Logout))
	mux.Handle("GET /api/me", auth.Protect(h.Me))

	mux.HandleFunc("GET /api/specializations", h.Specializations)
	mux.HandleFunc("GET /api/services", h.Services)
	mux.HandleFunc("GET /api/doctors", h.Doctors)
	mux.HandleFunc("GET /api/doctors/{id}/slots", h.Slots)
	mux.HandleFunc("GET /api/doctors/{id}/reviews", h.DoctorReviews)

	mux.Handle("POST /api/appointments", auth.Protect(h.CreateAppointment, "patient"))
	mux.Handle("GET /api/appointments/my", auth.Protect(h.MyAppointments, "patient"))
	mux.Handle("GET /api/appointments/day", auth.Protect(h.DoctorDay, "doctor"))
	mux.Handle("POST /api/appointments/{id}/cancel", auth.Protect(h.CancelAppointment, "patient", "admin"))
	mux.Handle("POST /api/appointments/{id}/record", auth.Protect(h.SaveRecord, "doctor"))
	mux.Handle("POST /api/appointments/{id}/reschedule", auth.Protect(h.RescheduleAppointment, "patient", "admin"))

	mux.Handle("GET /api/patients/{id}/teeth", auth.Protect(h.GetTeeth, "patient", "doctor"))
	mux.Handle("PUT /api/patients/{id}/teeth/{n}", auth.Protect(h.SetTooth, "doctor"))
	mux.Handle("GET /api/patients/{id}/teeth/{n}/history", auth.Protect(h.ToothHistory, "patient", "doctor"))

	mux.Handle("POST /api/reviews", auth.Protect(h.CreateReview, "patient"))
	mux.Handle("POST /api/reviews/{id}/hide", auth.Protect(h.HideReview, "admin"))
	mux.Handle("GET /api/admin/stats", auth.Protect(h.Stats, "admin"))
	mux.Handle("GET /api/admin/appointments", auth.Protect(h.AdminAppointments, "admin"))
	mux.Handle("POST /api/admin/doctors", auth.Protect(h.AdminCreateDoctor, "admin"))
	mux.Handle("PUT /api/admin/doctors/{id}", auth.Protect(h.AdminUpdateDoctor, "admin"))
	mux.Handle("DELETE /api/admin/doctors/{id}", auth.Protect(h.AdminDeleteDoctor, "admin"))
	mux.Handle("GET /api/admin/doctors/{id}/schedule", auth.Protect(h.AdminGetSchedule, "admin"))
	mux.Handle("PUT /api/admin/doctors/{id}/schedule", auth.Protect(h.AdminSetSchedule, "admin"))
	mux.Handle("POST /api/admin/services", auth.Protect(h.AdminCreateService, "admin"))
	mux.Handle("PUT /api/admin/services/{id}", auth.Protect(h.AdminUpdateService, "admin"))
	mux.Handle("DELETE /api/admin/services/{id}", auth.Protect(h.AdminDeleteService, "admin"))
	mux.Handle("GET /api/admin/events", auth.Protect(h.AdminEvents, "admin"))
	mux.Handle("GET /api/ws", auth.Protect(h.Events, "admin"))

	mux.Handle("/", http.FileServer(http.Dir("web")))

	srv := &http.Server{Addr: ":" + env("PORT", "8080"), Handler: auth.Logging(auth.CSRF(mux))}

	go worker.Run(ctx, pool, h.Hub, time.Hour)

	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		close(done)
	}()

	log.Printf("сервер запущен: http://localhost%s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
}
