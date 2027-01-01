"""Configure private-repository deployment without printing or persisting GitHub tokens.

Prerequisite: pip install --target .quartz/python PyNaCl
Run after the Quartz implementation has been pushed to its main branch.
"""

import base64
import json
import os
import pathlib
import sys
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / ".quartz/python"))
from nacl.public import PublicKey, SealedBox

TOKEN = os.environ.get("GH_TOKEN_YWAINZH") or os.environ.get("GITHUB_TOKEN_YWAINZH")
if not TOKEN:
    raise SystemExit("GH_TOKEN_YWAINZH or GITHUB_TOKEN_YWAINZH is required")
REPOSITORY = "ywainzh/obsidian-vault"


def request(method, endpoint, data=None):
    payload = None if data is None else json.dumps(data).encode()
    req = urllib.request.Request(
        "https://api.github.com" + endpoint,
        data=payload,
        method=method,
        headers={
            "Authorization": "Bearer " + TOKEN,
            "Accept": "application/vnd.github+json",
            "Content-Type": "application/json",
            "User-Agent": "Quartz-private-deployment",
        },
    )
    with urllib.request.urlopen(req, timeout=30) as response:
        body = response.read()
        return json.loads(body) if body else None


if request("GET", "/user")["login"] != "ywainzh":
    raise SystemExit("GitHub token account does not match repository owner ywainzh")
if not request("GET", "/repos/" + REPOSITORY)["private"]:
    raise SystemExit("The notes repository must remain private")
public_key = request("GET", "/repos/" + REPOSITORY + "/actions/secrets/public-key")
box = SealedBox(PublicKey(base64.b64decode(public_key["key"])))
secrets = {
    "ALIYUN_DEPLOY_KEY": (ROOT / ".quartz/deploy_key").read_text(),
    "ALIYUN_KNOWN_HOSTS": (ROOT / ".quartz/known_hosts").read_text(),
    "ALIYUN_HOST": "47.251.82.144",
}
for name, value in secrets.items():
    request(
        "PUT",
        "/repos/" + REPOSITORY + "/actions/secrets/" + name,
        {
            "key_id": public_key["key_id"],
            "encrypted_value": base64.b64encode(box.encrypt(value.encode())).decode(),
        },
    )
    print("Configured secret: " + name)
endpoint = "/repos/" + REPOSITORY + "/contents/.github/workflows/quartz-aliyun.yml"
try:
    existing = request("GET", endpoint + "?ref=main")
except urllib.error.HTTPError as error:
    if error.code != 404:
        raise
    existing = None
content = (ROOT / "deploy/notes-workflow.yaml").read_bytes()
if existing and base64.b64decode(existing["content"]) == content:
    print("Private deployment workflow is already up to date")
else:
    data = {
        "message": "ci: publish private notes to Aliyun",
        "branch": "main",
        "content": base64.b64encode(content).decode(),
    }
    if existing:
        data["sha"] = existing["sha"]
    result = request("PUT", endpoint, data)
    print("Private deployment workflow installed: " + result["commit"]["sha"][:12])
