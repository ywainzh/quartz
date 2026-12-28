#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
dir=$(cd "$(dirname "$0")" && pwd)
install -d -m 0755 /opt/quartz-app
install -d -m 0700 -o 10001 -g 10001 /var/lib/quartz-backend
install -m 0644 "$dir/compose.app.yaml" /opt/quartz-app/compose.yaml
install -m 0755 "$dir/deploy-container.sh" /usr/local/bin/quartz-deploy-container
printf 'quartz-deploy ALL=(root) NOPASSWD: /usr/local/bin/quartz-deploy-container ghcr.io/ywainzh/quartz-notes@sha256:*\n' > /etc/sudoers.d/quartz-container
chmod 0440 /etc/sudoers.d/quartz-container
visudo -cf /etc/sudoers.d/quartz-container
echo 'Container deployment prepared; initialize data and verify image before enabling production'
