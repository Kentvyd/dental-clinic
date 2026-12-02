package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestTokenRoundTrip проверяет, что созданный токен успешно читается обратно.
func TestTokenRoundTrip(t *testing.T) {
	Init("test")
	tok, err := newToken(7, "doctor")
	if err != nil {
		t.Fatal(err)
	}
	c, err := parseToken(tok)
	if err != nil || c.UserID != 7 || c.Role != "doctor" {
		t.Fatalf("неверные данные токена: %+v, %v", c, err)
	}
	if _, err := parseToken(tok + "x"); err == nil {
		t.Fatal("испорченный токен должен отклоняться")
	}
}

// TestProtectWithoutCookie проверяет, что без входа защищённый маршрут возвращает 401.
func TestProtectWithoutCookie(t *testing.T) {
	h := Protect(func(http.ResponseWriter, *http.Request) {})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("ожидали 401, получили %d", rec.Code)
	}
}

// TestProtectWrongRole проверяет, что пациент не может открыть маршрут врача.
func TestProtectWrongRole(t *testing.T) {
	Init("test")
	tok, _ := newToken(1, "patient")
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.AddCookie(&http.Cookie{Name: "token", Value: tok})
	rec := httptest.NewRecorder()
	Protect(func(http.ResponseWriter, *http.Request) {}, "doctor").ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("ожидали 403, получили %d", rec.Code)
	}
}

// TestCSRFBlocksPost проверяет, что POST без csrf-заголовка отклоняется.
func TestCSRFBlocksPost(t *testing.T) {
	h := CSRF(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/appointments", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("ожидали 403, получили %d", rec.Code)
	}
}
