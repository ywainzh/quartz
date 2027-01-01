#!/usr/bin/env python3
"""Explicit backend/builder pair deployment with note rollback."""
import fcntl,json,os,pathlib,re,subprocess,sys,tempfile,time,urllib.request
def run(a,**kw):return subprocess.run(a,check=True,**kw)
def write(p,t):
    temp=p.with_name(p.name+'.tmp');temp.write_text(t);os.replace(temp,p)
def main():
    if os.geteuid()!=0 or len(sys.argv)!=4:raise ValueError('Expected BACKEND BUILDER COMMIT')
    backend,builder,commit=sys.argv[1:]
    for image,name in [(backend,'quartz-backend'),(builder,'quartz-builder')]:
        if not re.fullmatch(r'ghcr.io/ywainzh/'+name+r'@sha256:[0-9a-f]{64}',image):raise ValueError('Invalid digest')
    if not re.fullmatch(r'[0-9a-f]{40}',commit):raise ValueError('Invalid commit')
    base=pathlib.Path('/opt/quartz-app')
    with open('/run/quartz-program.lock','w') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX)
        token=sys.stdin.readline().strip()
        with tempfile.TemporaryDirectory(prefix='quartz-registry-',dir='/run') as config:
            env=dict(os.environ,DOCKER_CONFIG=config)
            if token:run(['docker','login','ghcr.io','-u','ywainzh','--password-stdin'],input=token.encode(),env=env,stdout=subprocess.DEVNULL)
            for image in [backend,builder]:run(['docker','pull',image],env=env)
        old_backend=(base/'image.current').read_text().strip();old_builder=(base/'builder.current').read_text().strip()
        current=pathlib.Path('/srv/quartz/current');old_release=os.readlink(current)
        for attempt in range(335):
            state_path=pathlib.Path('/var/lib/quartz-sync/state.json')
            state=json.loads(state_path.read_text()) if state_path.exists() else {}
            if state.get('phase') not in ['fetch','build','publish']:break
            time.sleep(1)
        else:raise RuntimeError('Active note build did not finish; program update stopped')
        run(['systemctl','stop','quartz-sync'])
        try:
            write(base/'builder.current',builder+'\n')
            vault='/var/lib/quartz-sync/vault'
            notes=subprocess.check_output(['git','-c','safe.directory='+vault,'-C',vault,'rev-parse','HEAD'],text=True).strip()
            release='program-'+commit[:12]+'-'+str(time.time_ns())
            run(['/usr/local/bin/quartz-sync-runner','build',release,notes])
            run(['docker','compose','-f',str(base/'compose.yaml'),'up','-d'],env=dict(os.environ,QUARTZ_IMAGE=backend))
            for attempt in range(30):
                try:
                    with urllib.request.urlopen('http://127.0.0.1:8090/api/version',timeout=3) as r:
                        if json.load(r).get('commit')==commit:break
                except (OSError,ValueError):pass
                time.sleep(1)
            else:raise RuntimeError('Backend did not become ready')
            run(['/usr/local/bin/quartz-sync-runner','publish',release,notes])
            write(base/'image.previous',old_backend+'\n');write(base/'image.current',backend+'\n');write(base/'.env','QUARTZ_IMAGE='+backend+'\n')
            with open(base/'program-history.log','a') as f:f.write(json.dumps({'backend':backend,'builder':builder,'commit':commit,'at':time.time()})+'\n')
        except Exception:
            write(base/'builder.current',old_builder+'\n')
            temp=current.with_name('.rollback');temp.symlink_to(old_release);os.replace(temp,current)
            run(['docker','compose','-f',str(base/'compose.yaml'),'up','-d'],env=dict(os.environ,QUARTZ_IMAGE=old_backend))
            raise
        finally:run(['systemctl','start','quartz-sync'])
if __name__=='__main__':main()
