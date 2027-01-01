#!/usr/bin/env python3
"""Durable, coalescing GitHub -> Quartz synchronization. No third-party packages."""
import argparse
import hashlib
import hmac
import json
import os
import pathlib
import re
import subprocess
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

SHA = re.compile(r"^[0-9a-f]{40}$")

def atomic_json(path, value):
    path = pathlib.Path(path)
    temp = path.with_name(path.name + ".tmp")
    with open(temp, "w", encoding="utf-8") as f:
        json.dump(value, f); f.flush(); os.fsync(f.fileno())
    os.chmod(temp, 0o600)
    os.replace(temp, path)

def validate_delivery(secret, signature, body, event):
    expected = "sha256=" + hmac.new(secret, body, hashlib.sha256).hexdigest()
    if not hmac.compare_digest(expected, signature):
        raise ValueError("invalid-signature")
    data = json.loads(body)
    if event == "ping": return None
    if event != "push" or data.get("repository", {}).get("full_name") != "ywainzh/obsidian-vault":
        return None
    if data.get("ref") != "refs/heads/main" or data.get("deleted"): return None
    sha = data.get("after", "")
    if not SHA.fullmatch(sha): raise ValueError("invalid-commit")
    return sha

class Sync:
    def __init__(self, config):
        self.config = config
        self.lock = threading.RLock()
        self.wake = threading.Event()
        self.path = pathlib.Path(config["state_file"])
        self.path.parent.mkdir(parents=True, exist_ok=True)
        self.state = {"phase": "idle", "published": "", "desired": "", "deliveries": [], "attempt": 0}
        if self.path.exists(): self.state.update(json.loads(self.path.read_text()))
        if self.state["phase"] in ["fetch", "build", "publish"]:
            self.state.update(phase="queued", due=time.time())
        self.secret = pathlib.Path(config["secret_file"]).read_bytes().strip()
        if len(self.secret) < 32: raise ValueError("Webhook secret too short")

    def save(self, **changes):
        with self.lock:
            self.state.update(changes)
            atomic_json(self.path, self.state)

    def enqueue(self, sha, delivery=""):
        with self.lock:
            if delivery and delivery in self.state["deliveries"]: return
            if delivery: self.state["deliveries"] = (self.state["deliveries"] + [delivery])[-256:]
            if sha == self.state["published"] and self.state["phase"] == "idle":
                self.save(); return
            changes = {"desired":sha, "due":time.time()+2, "attempt":0}
            if self.state["phase"] not in ["fetch","build","publish"]: changes["phase"]="queued"
            self.save(**changes)
        self.wake.set()

    def command(self, args, timeout=35):
        env = dict(os.environ, GIT_TERMINAL_PROMPT="0", GIT_SSH_COMMAND=self.config["git_ssh_command"])
        p = subprocess.run(args, env=env, capture_output=True, text=True, timeout=timeout)
        if p.returncode: raise RuntimeError("command-failed:" + pathlib.Path(args[0]).name)
        return p.stdout.strip()

    def latest(self):
        sha = self.command(["git", "ls-remote", self.config["repository"], "refs/heads/main"]).split()[0]
        if not SHA.fullmatch(sha): raise RuntimeError("invalid-remote-commit")
        return sha

    def synchronize(self):
        start = time.monotonic()
        with self.lock: requested = self.state.get("desired", "")
        self.save(phase="fetch", started_at=time.time(), error="")
        vault = pathlib.Path(self.config["vault"])
        if not (vault/".git").exists():
            self.command(["git", "clone", "--no-checkout", self.config["repository"], str(vault)], 90)
        self.command(["git", "-C", str(vault), "-c", "core.hooksPath=/dev/null", "fetch", "origin", "main"], 60)
        sha = self.command(["git", "-C", str(vault), "rev-parse", "FETCH_HEAD"])
        with self.lock:
            if self.state.get("desired") == requested: self.save(desired=sha)
        self.command(["git", "-C", str(vault), "-c", "core.hooksPath=/dev/null", "checkout", "--force", "--detach", sha])
        fetch_seconds = time.monotonic()-start
        release = sha[:12] + "-" + str(time.time_ns())
        self.save(phase="build", building=sha)
        self.command(["sudo", "-n", self.config["runner"], "build", release, sha], 315)
        build_seconds = time.monotonic()-start-fetch_seconds
        latest = self.latest()
        if latest != sha:
            self.command(["sudo", "-n", self.config["runner"], "discard", release, sha])
            with self.lock:
                self.save(phase="queued")
                self.enqueue(latest)
            return
        self.save(phase="publish")
        self.command(["sudo", "-n", self.config["runner"], "publish", release, sha], 45)
        with self.lock:
            pending = self.state.get("desired") not in ["", sha]
            self.save(published=sha, release=release, phase="queued" if pending else "idle",
                      due=time.time()+2, attempt=0, published_at=time.time(),
                      timings={"fetch":round(fetch_seconds,3),"build":round(build_seconds,3),
                               "total":round(time.monotonic()-start,3)})
        print(json.dumps({"event":"published","commit":sha,"timings":self.state["timings"]}), flush=True)

    def loop(self):
        poll_at = 0
        while True:
            now = time.time()
            if now >= poll_at:
                poll_at = now+60
                try:
                    latest = self.latest()
                    if latest != self.state["published"] and self.state["phase"] == "idle": self.enqueue(latest)
                except Exception as error:
                    print(json.dumps({"event":"poll-failed","kind":type(error).__name__}), flush=True)
            if self.state["phase"] in ["queued","retry"] and now >= self.state.get("due",0):
                try: self.synchronize()
                except Exception as error:
                    stage = self.state["phase"]
                    attempt = self.state.get("attempt",0)+1
                    delay = [10,30,120][min(attempt-1,2)]
                    self.save(phase="retry", attempt=attempt, due=time.time()+delay, error=type(error).__name__, failed_stage=stage)
                    print(json.dumps({"event":"sync-failed","stage":stage,"kind":type(error).__name__,"retry_in":delay}),flush=True)
            self.wake.wait(0.5); self.wake.clear()

def handler(sync):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def reply(self, status, value):
            b=json.dumps(value).encode();self.send_response(status)
            self.send_header("Content-Type","application/json");self.send_header("Content-Length",str(len(b)))
            self.end_headers();self.wfile.write(b)
        def do_GET(self):
            if self.path == "/healthz": self.reply(200,{"ok":True})
            elif self.path == "/status":
                with sync.lock: self.reply(200,dict(sync.state))
            else:self.reply(404,{"error":"not-found"})
        def do_POST(self):
            if self.path != "/hooks/quartz": self.reply(404,{});return
            try:
                size=int(self.headers.get("Content-Length","0"))
                if size<=0 or size>2*1024*1024: self.reply(413,{});return
                self.connection.settimeout(5)
                body=self.rfile.read(size)
                if len(body)!=size: raise ValueError("incomplete-body")
                sha=validate_delivery(sync.secret,self.headers.get("X-Hub-Signature-256",""),body,self.headers.get("X-GitHub-Event",""))
                delivery=self.headers.get("X-GitHub-Delivery","")
                if sha:sync.enqueue(sha,delivery[:128])
                self.reply(202,{"queued":bool(sha)})
            except (ValueError, json.JSONDecodeError):self.reply(403,{"error":"invalid-delivery"})
            except OSError:self.reply(503,{"error":"queue-unavailable"})
    return Handler

if __name__ == "__main__":
    parser=argparse.ArgumentParser();parser.add_argument("--config",default="/etc/quartz-sync/config.json")
    args=parser.parse_args();sync=Sync(json.loads(pathlib.Path(args.config).read_text()))
    threading.Thread(target=sync.loop,daemon=True).start()
    ThreadingHTTPServer(("127.0.0.1",8093),handler(sync)).serve_forever()
