#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run through the authorized deployment command' >&2; exit 1; }
image=${1:?Usage: quartz-deploy-container IMAGE_DIGEST}
[[ $# -eq 1 && "$image" =~ ^ghcr.io/ywainzh/quartz-notes@sha256:[0-9a-f]{64}$ ]] || { echo 'Invalid image digest' >&2; exit 1; }
cd /opt/quartz-app
exec 9>/opt/quartz-app/deploy.lock
flock -w 180 9
previous=$(cat image.current 2>/dev/null || true)
[[ -f deploy-enabled ]] || { echo 'Production switch is not enabled yet' >&2; exit 1; }
docker pull "$image"
export QUARTZ_IMAGE="$image"
docker compose -f compose.yaml up -d --remove-orphans
healthy=false
for attempt in $(seq 1 30); do
    id=$(docker compose -f compose.yaml ps -q app)
    if [[ -n "$id" && "$(docker inspect -f '{{.State.Health.Status}}' "$id")" == healthy ]] && curl -fsS http://127.0.0.1:8090/api/version >/dev/null; then healthy=true; break; fi
    sleep 2
done
if [[ "$healthy" != true ]]; then
    if [[ -n "$previous" ]]; then
        export QUARTZ_IMAGE="$previous"
        docker compose -f compose.yaml up -d
    fi
    echo 'Health verification failed; restored previous image when available' >&2
    exit 1
fi
printf '%s\n' "$previous" > image.previous
printf '%s\n' "$image" > image.current
printf 'QUARTZ_IMAGE=%s\n' "$image" > .env
printf '%s %s\n' "$(date -u +%FT%TZ)" "$image" >> deploy-history.log
echo 'Application image deployed and healthy'
