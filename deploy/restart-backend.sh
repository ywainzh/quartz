#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 && $# -eq 0 ]] || { echo 'Run as root without arguments' >&2; exit 1; }
source=/srv/quartz/current/.backend/quartz-backend
[[ -f "$source" && ! -L "$source" && -x "$source" ]] || { echo 'Release backend is missing' >&2; exit 1; }
install -m 0755 -o root -g root "$source" /opt/quartz-backend/bin/quartz-backend.next
mv -f /opt/quartz-backend/bin/quartz-backend.next /opt/quartz-backend/bin/quartz-backend
systemctl restart quartz-backend
for attempt in $(seq 1 15); do
    if curl -fsS http://127.0.0.1:8090/healthz >/dev/null; then exit 0; fi
    sleep 1
done
echo 'Backend health check failed' >&2
exit 1
