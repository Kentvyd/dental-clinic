// Package auth содержит работу с паролями, JWT-сессиями и middleware (ЛР 7 и ЛР 10).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type ctxKey struct{}

// Claims — данные пользователя, которые лежат внутри JWT-токена.
type Claims struct {
	UserID int    `json:"uid"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

var secret []byte
var secureCookies bool

// SetSecureCookies включает Secure для работы за HTTPS-прокси.
func SetSecureCookies(enabled bool) { secureCookies = enabled }

// Init задаёт секретный ключ, которым подписываются токены.
func Init(key string) { secret = []byte(key) }

// HashPassword превращает пароль в bcrypt-хеш для хранения в базе.
func HashPassword(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), err
}

// CheckPassword сравнивает введённый пароль с хешем из базы.
func CheckPassword(hash, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(p)) == nil
}

// newToken создаёт подписанный JWT на 24 часа с id и ролью пользователя.
func newToken(userID int, role string) (string, error) {
	c := Claims{
		UserID: userID,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(secret)
}

// parseToken проверяет подпись и срок действия токена и возвращает его данные.
func parseToken(s string) (*Claims, error) {
	c := &Claims{}
	t, err := jwt.ParseWithClaims(s, c, func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !t.Valid {
		return nil, errors.New("недействительный токен")
	}
	return c, nil
}

// StartSession кладёт JWT в HttpOnly-cookie и выдаёт отдельный csrf-токен для защиты от CSRF.
func StartSession(w http.ResponseWriter, userID int, role string) error {
	tok, err := newToken(userID, role)
	if err != nil {
		return err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "token", Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: secureCookies, MaxAge: 86400})
	http.SetCookie(w, &http.Cookie{Name: "csrf", Value: hex.EncodeToString(raw), Path: "/",
		SameSite: http.SameSiteLaxMode, Secure: secureCookies, MaxAge: 86400})
	return nil
}

// EndSession удаляет cookie сессии (выход из системы).
func EndSession(w http.ResponseWriter) {
	for _, n := range []string{"token", "csrf"} {
		http.SetCookie(w, &http.Cookie{Name: n, Value: "", Path: "/", Secure: secureCookies, HttpOnly: n == "token", SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
}

// Protect оборачивает обработчик: требует вход и, если указаны роли, проверяет роль пользователя.
func Protect(h http.HandlerFunc, roles ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("token")
		if err != nil {
			deny(w, http.StatusUnauthorized, "требуется вход")
			return
		}
		claims, err := parseToken(c.Value)
		if err != nil {
			deny(w, http.StatusUnauthorized, "сессия недействительна")
			return
		}
		if len(roles) > 0 && !slices.Contains(roles, claims.Role) {
			deny(w, http.StatusForbidden, "недостаточно прав")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, claims)))
	})
}

// User возвращает данные текущего пользователя из контекста запроса.
func User(r *http.Request) *Claims {
	c, _ := r.Context().Value(ctxKey{}).(*Claims)
	return c
}

// CSRF для изменяющих запросов требует, чтобы заголовок X-CSRF-Token совпадал с cookie csrf.
func CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if !safe && r.URL.Path != "/api/login" && r.URL.Path != "/api/register" {
			c, err := r.Cookie("csrf")
			h := r.Header.Get("X-CSRF-Token")
			if err != nil || h == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(h)) != 1 {
				deny(w, http.StatusForbidden, "неверный CSRF-токен")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Logging пишет в лог метод, адрес и время выполнения каждого запроса (как в ЛР 7).
func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %v", r.Method, r.URL.Path, time.Since(start))
	})
}

// deny отправляет клиенту ошибку в формате JSON.
func deny(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
