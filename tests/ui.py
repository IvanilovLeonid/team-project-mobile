"""Run against the Go server with an isolated, seeded PostgreSQL database."""
import os
import secrets
from pathlib import Path
from uuid import uuid4

from playwright.sync_api import expect, sync_playwright


BASE_URL = os.getenv("BASE_URL", "http://localhost:8080").rstrip("/")
SHOTS = Path(os.getenv("SHOT_DIR", Path(__file__).resolve().parents[1] / "demo" / "screenshots"))
PASSWORD = secrets.token_urlsafe(24)


def click(page, action):
    page.locator(f'[data-act="{action}"]').first.click()


def shot(page, name):
    expect(page.locator("#progress")).to_be_empty()
    page.screenshot(path=SHOTS / f"web-{name}.png")


def authenticate(page, email):
    page.locator("#email").fill(email)
    page.locator("#password").fill(PASSWORD)
    click(page, "submit")


def register(page):
    page.goto(BASE_URL + "/")
    click(page, "register")
    email = f"guest-{uuid4().hex[:12]}@example.test"
    authenticate(page, email)
    expect(page.locator(".account")).to_contain_text(email)
    cookies = {c["name"]: c for c in page.context.cookies()}
    sid = cookies["sid"]
    assert sid["httpOnly"] and sid["sameSite"] == "Strict"
    assert sid["secure"] == BASE_URL.startswith("https://")
    assert not page.evaluate("document.cookie.split('; ').some(c => c.startsWith('sid='))")
    assert not cookies["csrf"]["httpOnly"]
    assert page.evaluate("localStorage.length") == 0
    return email


def choose_standard(page):
    click(page, "search")
    page.select_option("#type", label="Стандарт")
    expect(page.locator(".room")).to_have_count(1)
    click(page, "choose")
    expect(page.locator("h2")).to_contain_text("203")
    assert "8400" in "".join(page.inner_text("strong").split())


def layouts(page):
    for width, height in [(320, 640), (720, 360), (412, 920)]:
        page.set_viewport_size(dict(width=width, height=height))
        for action, selector in [("home", "#count"), ("search", ".room"), ("choose", "[data-act=book]")]:
            click(page, action)
            page.locator(selector).first.wait_for()
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        assert page.evaluate("window.goBack()")
        expect(page.locator("h1")).to_have_text("Номера")
    page.set_viewport_size(dict(width=390, height=844))
    click(page, "home")


def session_errors(page):
    url = BASE_URL + "/api/v1/bookings"
    # Inject errors only for these UI branches. The booking lifecycle uses the real API.
    for status, headers, message in [
        (403, {}, "Запрос отклонён"),
        (429, {"Retry-After": "17"}, "через 17 с."),
        (302, {"Location": BASE_URL + "/unexpected"}, "Нет ответа"),
    ]:
        page.route(url, lambda route: route.fulfill(status=status, headers=headers, body="{}"), times=1)
        click(page, "mine")
        expect(page.get_by_role("alert")).to_contain_text(message)
        expect(page).to_have_url(BASE_URL + "/")


def concurrent_booking(a, b):
    # Both guests have already opened the same room. Hold both requests until
    # the two clicks have happened, then let PostgreSQL decide the winner.
    url = BASE_URL + "/api/v1/bookings"
    pending = []

    def release_when_ready(route):
        pending.append(route)
        if len(pending) == 2:
            for request in pending:
                request.continue_()

    with a.expect_response(url) as first, b.expect_response(url) as second:
        for page in (a, b):
            page.route(url, release_when_ready, times=1)
            with page.expect_request(url):
                click(page, "book")
    assert sorted([first.value.status, second.value.status]) == [201, 409]
    winner, other = (a, b) if first.value.status == 201 else (b, a)
    expect(other.get_by_role("alert")).to_contain_text("уже занят")
    click(winner, "mine")
    click(winner, "ask")
    click(winner, "cancel")
    expect(winner.locator("h1")).to_have_text("Бронь отменена")


def lifecycle(a, b):
    response = a.goto(BASE_URL + "/")
    if not response or not response.ok or not a.locator("main#app").count():
        status = response.status if response else "no response"
        raise RuntimeError(
            f"Hotel app not found at {a.url} (HTTP {status}). "
            "Check BASE_URL. For Start-Hotel.cmd use http://127.0.0.1:18279."
        )
    expect(a.locator("h1")).to_have_text("Вход")
    shot(a, "01-auth")
    email = register(a)
    register(b)
    shot(a, "02-search")
    start = a.locator("#start_date").input_value()
    end = a.locator("#end_date").input_value()
    a.locator("#end_date").fill(start)
    click(a, "search")
    expect(a.get_by_role("alert")).to_contain_text("позже")
    a.locator("#end_date").fill(end)
    layouts(a)
    session_errors(a)
    for page in [a, b]:
        choose_standard(page)
    shot(a, "03-review")

    # Lose the session between selecting the room and submitting the form.
    a.context.clear_cookies()
    url = BASE_URL + "/api/v1/bookings"
    with a.expect_response(url) as expired:
        click(a, "book")
    assert expired.value.status == 401
    key = expired.value.request.headers["idempotency-key"]
    expect(a.get_by_role("alert")).to_contain_text("Сессия истекла")
    authenticate(a, email)
    expect(a.locator("h1")).to_have_text("Проверка брони")
    # A transport failure must not change the intent or trigger a silent retry.
    a.route(url, lambda route: route.abort(), times=1)
    with a.expect_request(url) as interrupted:
        click(a, "book")
    expect(a.get_by_role("alert")).to_contain_text("Нет ответа")
    assert interrupted.value.headers["idempotency-key"] == key
    with a.expect_response(url) as creation:
        click(a, "book")
    assert creation.value.status == 201
    assert key and creation.value.request.headers["idempotency-key"] == key
    assert "total" not in creation.value.request.post_data_json
    booking = creation.value.json()
    assert booking["total"] == 8400
    expect(a.locator("h1")).to_have_text("Номер забронирован")
    shot(a, "04-booked")

    with b.expect_response(BASE_URL + "/api/v1/bookings") as conflict:
        click(b, "book")
    assert conflict.value.status == 409
    expect(b.get_by_role("alert")).to_contain_text("уже занят")
    shot(b, "05-conflict")
    click(b, "mine")
    expect(b.locator("h2")).to_have_text("Здесь пока пусто")
    csrf = next(c["value"] for c in b.context.cookies() if c["name"] == "csrf")
    denied = b.request.post(
        f"{BASE_URL}/api/v1/bookings/{booking['id']}/cancel",
        headers={"X-CSRF-Token": csrf, "Origin": BASE_URL},
    )
    assert denied.status == 404

    a.reload()
    click(a, "mine")
    expect(a.locator(".ticket")).to_contain_text("203")
    expect(a.locator(".ticket")).to_contain_text("Активна")
    click(a, "ask")
    click(a, "cancel")
    expect(a.locator("h1")).to_have_text("Бронь отменена")
    click(a, "mine")
    expect(a.locator(".ticket")).to_contain_text("Отменена")
    expect(a.locator('[data-act="ask"]')).to_have_count(0)
    shot(a, "06-cancelled")
    click(b, "home")
    choose_standard(b)
    click(a, "home")
    choose_standard(a)
    concurrent_booking(a, b)
    click(a, "home")
    click(a, "logout")
    expect(a.locator("h1")).to_have_text("Вход")
    assert not {"sid", "csrf"} & {c["name"] for c in a.context.cookies()}
    a.reload()
    expect(a.locator("h1")).to_have_text("Вход")


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.getenv("CHROMIUM"))
        errors = []
        pages = []
        for _ in range(2):
            page = browser.new_page(viewport={"width": 390, "height": 844}, device_scale_factor=2,
                                    is_mobile=True, has_touch=True, locale="ru-RU")
            page.set_default_timeout(10000)
            page.on("pageerror", lambda e: errors.append(e))
            pages.append(page)
        lifecycle(*pages)
        assert not errors, errors
        browser.close()
        print("PASS: auth, cookies, layouts, errors, redirects, session retry, booking, concurrent conflict, IDOR, reload, cancellation, logout")
