"""Smoke tests against a disposable database loaded from migrations/schema.sql."""
import concurrent.futures
import http.cookiejar
import json
import os
import urllib.error
import urllib.request
from datetime import datetime, timedelta, timezone

BASE = os.environ.get("BASE_URL", "http://localhost:8080") + "/api"

class Client:
    def __init__(self, email=None):
        self.cookies = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(self.cookies))
        if email:
            self.call("/login", "POST", {"email": email, "password": "password123"}, 200)

    def call(self, path, method="GET", body=None, expected=200):
        headers = {"Content-Type": "application/json"}
        for cookie in self.cookies:
            if cookie.name == "csrf":
                headers["X-CSRF-Token"] = cookie.value
        request = urllib.request.Request(BASE + path, data=None if body is None else json.dumps(body).encode(), headers=headers, method=method)
        try:
            response = self.opener.open(request, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            status = response.code
            data = json.load(response)
        if expected is not None:
            assert status == expected, (method, path, status, data)
        return status, data

def main():
    guest = Client()
    patient = Client("ivanov@mail.ru")
    second = Client("sidorova@mail.ru")
    doctor = Client("petrov@clinic.ru")
    other = Client("kuznetsov@clinic.ru")
    admin = Client("admin@clinic.ru")
    # Seed: Ivanov had appointments with doctors 1 and 2, but not 3.
    other.call("/patients/1/teeth", expected=403)
    other.call("/patients/1/teeth/16", "PUT", {"status": "caries"}, 403)
    admin.call("/patients/1/teeth", expected=403)
    second.call("/patients/1/teeth", expected=403)
    doctor.call("/patients/1/teeth")
    guest.call("/appointments/my", expected=401)
    print("Access controls: OK")
    # Find a common free slot on a future working day.
    day = (datetime.now(timezone(timedelta(hours=4))) + timedelta(days=14)).date()
    while day.weekday() > 4:
        day += timedelta(days=1)
    slots = guest.call(f"/doctors/1/slots?date={day}")[1]
    slots2 = guest.call(f"/doctors/3/slots?date={day}")[1]
    slot = next(s for s in slots if s in slots2)
    # Two clients compete for the same interval.
    def book(client):
        return client.call("/appointments", "POST", {"doctor_id": 1, "starts_at": slot}, None)
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        results = list(pool.map(book, [patient, second]))
    assert sorted(status for status, _ in results) == [201, 409], results
    winner = patient if results[0][0] == 201 else second
    appt = next(body["id"] for status, body in results if status == 201)
    winner.call("/appointments", "POST", {"doctor_id": 3, "starts_at": slot}, 409)
    # An empty schedule must not invalidate existing appointments.
    admin.call("/admin/doctors/1/schedule", "PUT", {"days": []}, 409)
    print("Concurrent booking, patient overlap, schedule guard: OK")
    # Complete a seeded or newly booked consultation once, verify revenue stays fixed.
    before = admin.call("/admin/stats")[1]
    body = {"complaints": "Smoke test", "diagnosis": "Test", "notes": "", "items": [{"service_id": 2, "tooth_number": 16}]}
    doctor.call(f"/appointments/{appt}/record", "POST", body)
    after = admin.call("/admin/stats")[1]
    doctor.call(f"/appointments/{appt}/record", "POST", body, 409)
    assert admin.call("/admin/stats")[1] == after, (before, after)
    print("Repeated completion: OK")

if __name__ == "__main__":
    main()
