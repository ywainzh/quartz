#!/usr/bin/env python3
"""Fixed sudo boundary: build/publish Quartz only, never arbitrary Docker commands."""
import datetime
import fcntl
import json
import os
import pathlib
import re
import shutil
import subprocess
import sys
import time

def atomic(path,text):
    temp=path.with_name(path.name+".tmp");temp.write_text(text);os.replace(temp,path)

def validate_site(root, sha):
    if not (root/"index.html").is_file():raise ValueError("Missing homepage")
    if not json.loads((root/"static/contentIndex.json").read_text()):raise ValueError("Empty index")
    meta=json.loads((root/"release.json").read_text())
    if meta["notesCommit"]!=sha:raise ValueError("Commit mismatch")
    forbidden=re.compile(r"(^|/)(\.git|\.obsidian|\.github|AGENTS\.md|agent\.md|\.env[^/]*)(/|$)|\.(pem|key)$")
    for f in root.rglob("*"):
        if f.is_symlink() or forbidden.search(f.relative_to(root).as_posix()):raise ValueError("Unsafe release")
    for n in ["index.html.gz","static/contentIndex.json.gz"]:
        if not (root/n).is_file():raise ValueError("Missing compression")
    return meta

def main():
    if os.geteuid()!=0:raise ValueError("Root runner required")
    if len(sys.argv)!=4:raise ValueError("Usage: quartz-sync-runner build|publish|discard RELEASE SHA")
    mode,release,sha=sys.argv[1:]
    if mode not in ["build","publish","discard"] or not re.fullmatch(r"[a-zA-Z0-9_-]{1,100}",release) or not re.fullmatch(r"[0-9a-f]{40}",sha):raise ValueError("Invalid arguments")
    base=pathlib.Path('/srv/quartz');builds=pathlib.Path('/var/lib/quartz-sync/build')
    output=builds/release
    for p in [base,builds]:
        if p.resolve()!=p or not p.is_dir():raise ValueError("Invalid fixed root")
    with open('/run/quartz-release.lock','w') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX)
        if output.is_symlink():raise ValueError("Invalid build output")
        if mode=='discard':
            if output.exists():shutil.rmtree(output)
            return
        if mode=='build':
            image=pathlib.Path('/opt/quartz-app/builder.current').read_text().strip()
            if not re.fullmatch(r"(?:ghcr.io/ywainzh/quartz-builder@)?sha256:[0-9a-f]{64}",image):raise ValueError("Invalid builder digest")
            if output.exists():shutil.rmtree(output)
            output.mkdir();os.chown(output,10002,10002)
            name='quartz-build-'+release
            cmd=['docker','run','--name',name,'--rm','--network','none','--cpus','2','--memory','1536m','--memory-swap','1536m','--pids-limit','256','--cap-drop','ALL','--security-opt','no-new-privileges',
                 '-e','CI=true','-e','QUARTZ_OFFLINE_BUILD=true','-e','OBSIDIAN_VAULT_PATH=/vault','-e','QUARTZ_OUTPUT_PATH=/output','-e','QUARTZ_NOTES_COMMIT='+sha,
                 '--mount','type=bind,src=/var/lib/quartz-sync/vault,dst=/vault,readonly',
                 '--mount','type=bind,src='+str(output)+',dst=/output',image]
            try:subprocess.run(cmd,check=True,timeout=300)
            finally:subprocess.run(['docker','rm','-f',name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            validate_site(output,sha)
            # Failed/stale builds must not accumulate indefinitely.
            for p in builds.iterdir():
                if p!=output and p.is_dir() and not p.is_symlink() and time.time()-p.stat().st_mtime>3600:shutil.rmtree(p)
            return
        validate_site(output,sha)
        releases=base/'releases';destination=releases/release
        if destination.exists():raise ValueError('Release already exists')
        shutil.copytree(output,destination)
        # Retain only fingerprinted resources, never deleted notes or attachments.
        prior=sorted([p for p in releases.iterdir() if p.is_dir() and not p.is_symlink() and p!=destination],key=lambda p:p.stat().st_mtime,reverse=True)
        asset=re.compile(r'^(?:static/resource-[^/]+-[0-9a-f]{8}|(?:component|index|postscript|prescript)-[0-9a-f]{8})\.(?:js|css)(?:\.gz)?$')
        own=[f.relative_to(destination).as_posix() for f in destination.rglob('*') if f.is_file() and asset.fullmatch(f.relative_to(destination).as_posix())]
        metadata=json.loads((destination/'release.json').read_text());metadata['ownAssets']=own
        (destination/'release.json').write_text(json.dumps(metadata)+'\n')
        for previous in prior[:2]:
            previous_meta=json.loads((previous/'release.json').read_text()) if (previous/'release.json').exists() else {}
            previous_own=set(previous_meta.get('ownAssets',[]))
            for f in previous.rglob('*'):
                relative=f.relative_to(previous)
                if f.is_file() and not f.is_symlink() and relative.as_posix() in previous_own and asset.fullmatch(relative.as_posix()) and not (destination/relative).exists():
                    (destination/relative).parent.mkdir(parents=True,exist_ok=True);shutil.copy2(f,destination/relative)
        for f in destination.rglob('*'):os.chmod(f,0o755 if f.is_dir() else 0o644)
        os.chmod(destination,0o755)
        old=os.readlink(base/'current') if (base/'current').is_symlink() else None
        temp=base/('.current-'+release);temp.symlink_to('releases/'+release);os.replace(temp,base/'current')
        try:
            # Public health plus anonymous protection; no private content in logs.
            import urllib.request,urllib.error
            for route in ['/healthz','/api/version']:
                with urllib.request.urlopen('http://127.0.0.1:8090'+route,timeout=5) as r:
                    if r.status!=200:raise ValueError('Health failure')
                    if route=='/api/version' and json.load(r).get('notesCommit')!=sha:raise ValueError('Running note commit mismatch')
            class NoRedirect(urllib.request.HTTPRedirectHandler):
                def redirect_request(self,*args):return None
            try:
                urllib.request.build_opener(NoRedirect).open('http://127.0.0.1:8090/static/contentIndex.json',timeout=5)
                raise ValueError('Anonymous index was exposed')
            except urllib.error.HTTPError as e:
                if e.code!=302:raise
            with open('/opt/quartz-app/notes-history.log','a') as f:f.write(json.dumps({'release':release,'notesCommit':sha,'at':datetime.datetime.now(datetime.timezone.utc).isoformat()})+'\n')
        except Exception:
            if old:
                temp.symlink_to(old);os.replace(temp,base/'current')
            raise
        # Keep current plus two previous releases. Requests have ample time to finish.
        for p in prior[2:]:
            if time.time()-p.stat().st_mtime>300 and p.resolve().parent==releases.resolve():shutil.rmtree(p)
        shutil.rmtree(output)
        print(json.dumps({'published':sha,'release':release}))

if __name__=='__main__':main()
