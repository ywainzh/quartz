"""Configure this knowledge base's Cloudflare rules and protected origin files."""
import argparse
import ipaddress
import json
import os
import pathlib
import secrets
import subprocess
import urllib.error
import urllib.request

ZONE = "80d7d9416ba450b5a851c18695ee83ae"
HOST = "obsidian.0222999.xyz"
HEADERS = {"Authorization": "Bearer " + os.environ["CLOUDFLARE_API_TOKEN"], "Content-Type": "application/json"}

def api(method, endpoint, body=None):
    request = urllib.request.Request("https://api.cloudflare.com/client/v4" + endpoint,
        data=json.dumps(body).encode() if body is not None else None, headers=HEADERS, method=method)
    with urllib.request.urlopen(request, timeout=30) as response:
        value = json.load(response)
    if not value.get("success"):
        raise RuntimeError("Cloudflare rule configuration failed")
    return value["result"]

def rule(phase, ref, payload):
    endpoint = f"/zones/{ZONE}/rulesets/phases/{phase}/entrypoint"
    try:
        existing = api("GET", endpoint)
    except urllib.error.HTTPError as error:
        if error.code != 404:
            raise
        api("POST", f"/zones/{ZONE}/rulesets",
            {"name": "Knowledge base " + phase, "kind": "zone", "phase": phase, "rules": [payload]})
        return
    previous = next((r for r in existing["rules"] if r.get("ref") == ref), None)
    path = f"/zones/{ZONE}/rulesets/{existing['id']}/rules"
    api("PATCH" if previous else "POST", path + ("/" + previous["id"] if previous else ""), payload)

def ssh_write(remote, blob):
    subprocess.run(["ssh", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "aliyun-server",
        "umask 077; cat > " + remote], input=blob, stdout=subprocess.DEVNULL, check=True)

parser = argparse.ArgumentParser()
parser.add_argument("--private-dir", required=True)
parser.add_argument("--enable-proxy", action="store_true")
parser.add_argument("--prepare-files-only", action="store_true")
args = parser.parse_args()
private = pathlib.Path(args.private_dir)
private.mkdir(parents=True, exist_ok=True)
credentials_file = private / "origin.json"
if credentials_file.exists():
    origin = json.loads(credentials_file.read_text())["origin"]
else:
    origin = secrets.token_urlsafe(32)
    credentials_file.write_text(json.dumps({"origin": origin}), encoding="utf-8")
    os.chmod(credentials_file, 0o600)
expression = f'http.host eq "{HOST}"'
if not args.prepare_files_only:
    rule("http_request_late_transform", "quartz_origin_header",
    {"ref": "quartz_origin_header", "description": "Knowledge base origin authentication",
     "expression": expression, "action": "rewrite", "enabled": True,
     "action_parameters": {"headers": {"x-quartz-origin": {"operation": "set", "value": origin}}}})
    rule("http_request_cache_settings", "quartz_no_cache",
    {"ref": "quartz_no_cache", "description": "Knowledge base authentication and share checks",
     "expression": expression, "action": "set_cache_settings", "enabled": True,
     "action_parameters": {"cache": False}})
    rule("http_config_settings", "quartz_strict_tls",
    {"ref": "quartz_strict_tls", "description": "Knowledge base strict origin TLS",
     "expression": expression, "action": "set_config", "enabled": True,
     "action_parameters": {"ssl": "strict"}})
    api("PATCH", f"/zones/{ZONE}/settings/tls_client_auth", {"value": "on"})

ranges = []
with urllib.request.urlopen("https://api.cloudflare.com/client/v4/ips", timeout=20) as response:
    ip_list = json.load(response)["result"]
for value in ip_list["ipv4_cidrs"] + ip_list["ipv6_cidrs"]:
    ranges.append(str(ipaddress.ip_network(value)))
with urllib.request.urlopen("https://developers.cloudflare.com/ssl/static/authenticated_origin_pull_ca.pem", timeout=20) as response:
    ca = response.read()
if b"BEGIN CERTIFICATE" not in ca:
    raise RuntimeError("Cloudflare origin CA download failed")
geo = "geo $realip_remote_addr $quartz_cloudflare_peer {\n    default 0;\n"
geo += "".join("    " + network + " 1;\n" for network in ranges) + "}\n"
geo += 'map $http_x_quartz_origin $quartz_origin_valid {\n    default 0;\n    "' + origin + '" 1;\n}\n'
realip = "".join("set_real_ip_from " + network + ";\n" for network in ranges)
realip += "real_ip_header CF-Connecting-IP;\nreal_ip_recursive on;\n"
guard = "ssl_client_certificate /etc/nginx/quartz-security/origin-ca.pem;\nssl_verify_client on;\n"
guard += "if ($quartz_cloudflare_peer = 0) { return 404; }\nif ($quartz_origin_valid = 0) { return 404; }\n"
subprocess.run(["ssh", "-T", "-o", "BatchMode=yes", "aliyun-server",
    "install -d -m 700 /etc/nginx/quartz-security; cp -an /etc/nginx/sites-available/quartz-private.conf /opt/quartz-app/nginx-before-security.conf"], check=True)
ssh_write("/etc/nginx/quartz-security/origin-ca.pem", ca)
ssh_write("/etc/nginx/quartz-security/realip.conf", realip.encode())
ssh_write("/etc/nginx/quartz-security/guard.conf", guard.encode())
ssh_write("/etc/nginx/conf.d/quartz-origin.conf", geo.encode())
print("Host-specific header, cache bypass, strict TLS and origin authentication prepared")
if args.enable_proxy:
    records = api("GET", f"/zones/{ZONE}/dns_records?name={HOST}")
    assert len(records) == 1
    api("PATCH", f"/zones/{ZONE}/dns_records/{records[0]['id']}", {"proxied": True})
    print("Knowledge base DNS proxy enabled")
