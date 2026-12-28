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
if IFS= read -r registry_token && [[ -n "$registry_token" ]]; then
    registry_config=$(mktemp -d /run/quartz-registry.XXXXXX)
    chmod 0700 "$registry_config"
    export DOCKER_CONFIG="$registry_config"
    trap 'rm -rf "$registry_config"' EXIT
    printf '%s' "$registry_token" | docker login ghcr.io -u ywainzh --password-stdin >/dev/null
    unset registry_token
fi
if ! docker image inspect "$image" >/dev/null 2>&1; then docker pull "$image"; fi
if [[ ! -f /var/lib/quartz-backend/quartz.sqlite ]]; then
    [[ -s /root/quartz-bootstrap/admin-password ]] || { echo 'Protected administrator password is missing' >&2; exit 1; }
    docker run --rm -i --read-only --cap-drop=ALL --security-opt no-new-privileges \
        -v /var/lib/quartz-backend:/data "$image" --set-password --data /data < /root/quartz-bootstrap/admin-password
fi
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
if [[ ! -f migrated ]]; then
    [[ -s nginx-container.conf ]] || { echo 'Prepared proxy configuration is missing' >&2; exit 1; }
    cp -a /etc/nginx/sites-available/quartz-private.conf nginx-before-container.conf
    install -m 0644 nginx-container.conf /etc/nginx/sites-available/quartz-private.conf
    if ! nginx -t; then
        cp -a nginx-before-container.conf /etc/nginx/sites-available/quartz-private.conf
        exit 1
    fi
    systemctl reload nginx
    touch migrated
fi
verified=false
for attempt in $(seq 1 15); do
    health=$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' https://obsidian.0222999.xyz/healthz)
    protected=$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' https://obsidian.0222999.xyz/static/contentIndex.json)
    if [[ "$health" == 200 && "$protected" == 302 ]]; then verified=true; break; fi
    sleep 2
done
if [[ "$verified" != true ]]; then
    if [[ -n "$previous" ]]; then
        export QUARTZ_IMAGE="$previous"
        docker compose -f compose.yaml up -d
    else
        cp -a nginx-before-container.conf /etc/nginx/sites-available/quartz-private.conf
        nginx -t && systemctl reload nginx
        rm -f migrated
    fi
    echo "Production checks failed (health=$health, index=$protected); restored previous configuration" >&2
    exit 1
fi
printf '%s\n' "$previous" > image.previous
printf '%s\n' "$image" > image.current
printf 'QUARTZ_IMAGE=%s\n' "$image" > .env
printf '%s %s\n' "$(date -u +%FT%TZ)" "$image" >> deploy-history.log
echo 'Application image deployed and healthy'
