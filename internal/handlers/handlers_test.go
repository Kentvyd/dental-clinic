package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestValidTooth проверяет номера зубов по системе FDI.
func TestValidTooth(t *testing.T) {
	cases := map[int]bool{11: true, 18: true, 28: true, 38: true, 48: true, 19: false, 0: false, 9: false, 50: false, 55: false, 110: false}
	for n, want := range cases {
		if got := validTooth(n); got != want {
			t.Errorf("validTooth(%d) = %v, ожидали %v", n, got, want)
		}
	}
}

// TestRegisterValidation проверяет, что неверные данные регистрации отклоняются до обращения к базе.
func TestRegisterValidation(t *testing.T) {
	h := &Handler{}
	body := `{"email":"bad","password":"123","full_name":""}`
	rec := httptest.NewRecorder()
	h.Register(rec, httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ожидали 400, получили %d", rec.Code)
	}
}

// TestBadJSON проверяет, что сломанный JSON даёт ошибку 400.
func TestBadJSON(t *testing.T) {
	h := &Handler{}
	rec := httptest.NewRecorder()
	h.Login(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ожидали 400, получили %d", rec.Code)
	}
}

// TestPaging проверяет значения пагинации по умолчанию и ограничение максимума.
func TestPaging(t *testing.T) {
	l, o := paging(httptest.NewRequest(http.MethodGet, "/x?limit=500&offset=-3", nil))
	if l != 20 || o != 0 {
		t.Fatalf("получили limit=%d offset=%d", l, o)
	}
}

// TestValidateDays проверяет правила проверки графика работы врача.
func TestValidateDays(t *testing.T) {
	ok := []scheduleDay{{1, "09:00", "17:00"}, {2, "10:00", "14:30"}}
	if err := validateDays(ok); err != nil {
		t.Fatalf("корректный график отклонён: %v", err)
	}
	bad := [][]scheduleDay{
		{{0, "09:00", "17:00"}},
		{{8, "09:00", "17:00"}},
		{{1, "09:00", "17:00"}, {1, "10:00", "12:00"}},
		{{1, "9am", "17:00"}},
		{{1, "17:00", "09:00"}},
	}
	for i, days := range bad {
		if validateDays(days) == nil {
			t.Errorf("случай %d: ожидали ошибку", i)
		}
	}
}

// TestServiceInputValid проверяет проверку данных услуги.
func TestServiceInputValid(t *testing.T) {
	if !(serviceInput{Name: "Чистка", Price: 5000, DurationMin: 60}).valid() {
		t.Error("корректная услуга отклонена")
	}
	if (serviceInput{Name: " ", Price: 100, DurationMin: 30}).valid() {
		t.Error("пустое название должно отклоняться")
	}
	if (serviceInput{Name: "x", Price: -1, DurationMin: 30}).valid() {
		t.Error("отрицательная цена должна отклоняться")
	}
}

// TestAdminCreateDoctorValidation проверяет, что неполные данные врача отклоняются до обращения к базе.
func TestAdminCreateDoctorValidation(t *testing.T) {
	h := &Handler{}
	rec := httptest.NewRecorder()
	h.AdminCreateDoctor(rec, httptest.NewRequest(http.MethodPost, "/api/admin/doctors", strings.NewReader(`{"email":"a@b.ru"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("ожидали 400, получили %d", rec.Code)
	}
}

func TestBookingOverlap(t *testing.T) {
	base := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	if !overlaps(base.Add(30*time.Minute), end.Add(30*time.Minute), base, end) {
		t.Fatal("пересечение должно обнаруживаться")
	}
	if overlaps(end, end.Add(30*time.Minute), base, end) {
		t.Fatal("соседние интервалы не пересекаются")
	}
}

func TestRegistrationBounds(t *testing.T) {
	if !validRegistration("patient@example.org", "password123", "Пациент", "") {
		t.Fatal("корректные данные отклонены")
	}
	for _, email := range []string{"@", "a@", "Name <a@b.ru>"} {
		if validRegistration(email, "password123", "Пациент", "") {
			t.Errorf("некорректный email принят: %s", email)
		}
	}
	if validRegistration("a@b.ru", strings.Repeat("x", 73), "Пациент", "") {
		t.Fatal("пароль длиннее 72 байт принят")
	}
}
