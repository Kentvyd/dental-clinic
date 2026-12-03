"""Browser evidence on a fresh disposable database, without mocked API responses."""
from datetime import datetime, timedelta, timezone
from pathlib import Path
import os
from playwright.sync_api import sync_playwright, expect

BASE = os.environ.get("BASE_URL", "http://localhost:8080")
OUT = Path("coursework-evidence/screenshots")
OUT.mkdir(parents=True, exist_ok=True)
DAY = (datetime.now(timezone(timedelta(hours=4))) + timedelta(days=14)).date()
while DAY.weekday() > 4:
    DAY += timedelta(days=1)

def snap(page, name):
    page.screenshot(path=str(OUT / (name + ".png")), full_page=True, animations="disabled")

def route(page, path, selector):
    page.goto(BASE + "/#" + path)
    page.locator(selector).first.wait_for(state="visible")

def login(page, email, password="password123"):
    route(page, "/login", "#go")
    page.locator("#em").fill(email)
    page.locator("#pw").fill(password)
    with page.expect_response(lambda r: r.url.endswith("/api/login") and r.request.method == "POST") as result:
        page.locator("#go").click()
    assert result.value.status == 200
    page.wait_for_function("!location.hash.includes('/login')")

def run():
    with sync_playwright() as p:
        browser = p.chromium.launch()
        def new():
            page = browser.new_context(viewport={"width": 1100, "height": 850}, device_scale_factor=1, timezone_id="Europe/Samara").new_page()
            page.on("pageerror", lambda error: print("BROWSER ERROR:", error, flush=True))
            return page
        guest = new()
        route(guest, "/", "[data-reviews]")
        guest.locator("[data-reviews=\'2\']").click()
        guest.locator(".reviews .review").first.wait_for()
        snap(guest, "10_01_home")
        route(guest, "/book?doctor=1", "#date")
        guest.locator("#date").fill(str(DAY))
        guest.locator("#slots button").first.wait_for()
        snap(guest, "10_02_slots")
        route(guest, "/register", "#go")
        guest.locator("#fn").fill("Тестовый Пациент")
        guest.locator("#ph").fill("+79000000123")
        guest.locator("#bd").fill("2000-01-01")
        guest.locator("#gender").select_option("M")
        guest.locator("#em").fill("demo@example.test")
        guest.locator("#pw").fill("demo-password-123")
        snap(guest, "10_03_register")
        with guest.expect_response(lambda r: r.url.endswith("/api/register") and r.request.method == "POST") as registration:
            guest.locator("#go").click()
        assert registration.value.status == 201
        expect(guest.locator("#app h2").first).to_have_text("Мои записи")

        patient = new()
        route(patient, "/login", "#go")
        patient.locator("#em").fill("ivanov@mail.ru")
        patient.locator("#pw").fill("wrong-password")
        patient.locator("#go").click()
        expect(patient.locator("#msg")).to_have_text("неверный email или пароль")
        snap(patient, "10_13_error")
        patient.locator("#pw").fill("password123")
        snap(patient, "10_04_login")
        with patient.expect_response(lambda r: r.url.endswith("/api/login")) as logged:
            patient.locator("#go").click()
        assert logged.value.status == 200
        expect(patient.locator("#app h2").first).to_have_text("Мои записи")
        patient.locator("button.tooth[data-n='16']").click()
        expect(patient.locator("#toothBox")).to_contain_text("История лечения")
        expect(patient.locator("#toothBox")).to_contain_text("Установка пломбы")
        snap(patient, "10_05_cabinet")

        admin = new()
        login(admin, "admin@clinic.ru")
        expect(admin.locator("#wsState")).to_contain_text("подключено")
        admin.locator("#adate").fill(str(DAY))

        route(patient, "/book?doctor=1", "#date")
        patient.locator("#date").fill(str(DAY))
        patient.locator("#slots button").first.wait_for()
        with patient.expect_response(lambda r: r.url.endswith("/api/appointments") and r.request.method == "POST") as created:
            patient.locator("#slots button").first.click()
        assert created.value.status == 201
        appt = created.value.json()["id"]
        expect(patient.locator(f"[data-resched='{appt}']")).to_be_visible()
        expect(admin.locator("#feed")).to_contain_text("Новая запись на приём")
        expect(admin.locator(f"#ap-{appt}")).to_be_visible()
        snap(admin, "10_09_admin")
        snap(patient, "10_14_created")
        patient.locator(f"[data-resched='{appt}']").click()
        patient.locator("#rdate").fill(str(DAY))
        patient.locator("#rslots button").first.wait_for()
        snap(patient, "10_06_reschedule")
        with patient.expect_response(lambda r: r.url.endswith(f"/{appt}/reschedule")) as moved:
            patient.locator("#rslots button").first.click()
        assert moved.value.status == 200
        expect(admin.locator("#feed")).to_contain_text("Запись перенесена")
        doctor = new()
        login(doctor, "petrov@clinic.ru")
        doctor.locator("#day").fill(str(DAY))
        doctor.locator(f"[data-id='{appt}']").click()
        doctor.locator("button.tooth[data-n='26']").click()
        expect(doctor.locator("#toothBox")).to_contain_text("Сохранить статус")
        doctor.locator("#st").select_option("caries")
        with doctor.expect_response(lambda r: r.url.endswith("/teeth/26") and r.request.method == "PUT") as status:
            doctor.locator("#saveSt").click()
        assert status.value.status == 200
        expect(doctor.locator("#toothBox")).to_contain_text("Кариес")
        snap(doctor, "10_07_teeth")
        doctor.locator("#c").fill("Боль от холодного в верхнем зубе")
        doctor.locator("#d").fill("Кариес зуба 26")
        doctor.locator("#n").fill("Учебный пример")
        doctor.locator("#add").click()
        doctor.locator("#items select").select_option("2")
        doctor.locator("#items input").fill("26")
        snap(doctor, "10_08_record")
        with doctor.expect_response(lambda r: r.url.endswith(f"/{appt}/record")) as completed:
            doctor.locator("#save").evaluate("(button) => button.click()")
        assert completed.value.status == 200
        expect(admin.locator("#feed")).to_contain_text("Приём завершён")
        patient.reload()
        expect(patient.locator(f"[data-review='{appt}']")).to_be_visible()
        answers = iter(["5", "Учебный отзыв"])
        patient.on("dialog", lambda dialog: dialog.accept(next(answers)))
        with patient.expect_response(lambda r: r.url.endswith("/api/reviews") and r.request.method == "POST") as review:
            patient.locator(f"[data-review='{appt}']").click()
        assert review.value.status == 201
        expect(patient.locator(f"[data-review='{appt}']")).to_have_count(0)
        snap(patient, "10_15_review")
        admin.locator("[data-tab='doctors']").click()
        admin.locator("[data-sch='1']").click()
        expect(admin.locator("#sch-save")).to_be_visible()
        snap(admin, "10_10_doctors")
        admin.locator("[data-tab='services']").click()
        admin.locator("#addSrv").click()
        expect(admin.locator("#s-save")).to_be_visible()
        snap(admin, "10_11_services")
        admin.locator("[data-tab='stats']").click()
        expect(admin.locator("#tab")).to_contain_text("выручка")
        snap(admin, "10_12_stats")
        browser.close()
        print("Real browser screenshots captured:", len(list(OUT.glob("*.png"))))

if __name__ == "__main__":
    run()
