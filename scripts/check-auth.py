"""Exercise real login, protected resources and logout without displaying credentials."""

import http.cookiejar
import json
import pathlib
import time
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
SITE = "https://obsidian.0222999.xyz"
AUTH = "https://auth.obsidian.0222999.xyz"


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


cookies = http.cookiejar.CookieJar()
client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cookies), NoRedirect())


def request(url, data=None):
    headers = {"User-Agent": "Quartz-auth-verification"}
    if data is not None:
        headers.update({"Content-Type": "application/json", "Origin": AUTH, "Referer": AUTH + "/", "X-Requested-With": "XMLHttpRequest"})
    req = urllib.request.Request(url, headers=headers, data=None if data is None else json.dumps(data).encode())
    try:
        with client.open(req, timeout=30) as response:
            return response.status, response.headers, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.headers, error.read()


assets = [*list((ROOT / "public/static/fonts").glob("*.woff2")), *list((ROOT / "public/static/fonts").glob("*.ttf"))]
protected = ["/", "/static/contentIndex.json", "/404.html", "/missing-resource.png"]
if assets:
    protected.append("/static/fonts/" + assets[0].name)
for route in protected:
    status, headers, _ = request(SITE + route)
    assert status == 302 and headers["Location"].startswith(AUTH), "Unauthenticated resource was not protected"
print("Unauthenticated pages, index, error page and assets redirect to login")
assert request(AUTH + "/api/health")[0] == 200
assert request(AUTH + "/")[0] == 200
status, _, _ = request(AUTH + "/api/firstfactor", {"username": "admin", "password": "invalid-verification-password", "keepMeLoggedIn": False, "targetURL": SITE})
assert status in (401, 403), "Incorrect password was accepted"
password = (ROOT / ".quartz/admin-password").read_text().strip()
for remember in (False, True):
    status, _, _ = request(AUTH + "/api/firstfactor", {"username": "admin", "password": password, "keepMeLoggedIn": remember, "targetURL": SITE})
    assert status == 200, "Login failed"
    session = next(cookie for cookie in cookies if cookie.name == "obsidian_session")
    assert session.secure and session.has_nonstandard_attr("HttpOnly"), "Session cookie must be Secure and HttpOnly"
    assert session.expires is not None and abs(session.expires - time.time() - 30 * 24 * 60 * 60) < 120, "Session cookie must expire in 30 days"
    assert not session.discard, "Login must survive closing the browser"
    cookies.clear_session_cookies()
    status, headers, page = request(SITE + "/")
    assert status == 200 and "个人知识库".encode() in page
    assert "no-store" in headers.get("Cache-Control", "")
    status, _, body = request(SITE + "/static/contentIndex.json")
    index = json.loads(body)
    assert status == 200 and len(index) > 1
    if assets:
        assert request(SITE + protected[-1])[0] == 200
    print(f"Login (remember={remember}) grants access with a persistent 30-day secure session cookie")
    assert request(AUTH + "/api/logout", {})[0] == 200
    assert request(SITE + "/static/contentIndex.json")[0] == 302
    print("Logout revokes access; no-store headers verified")
