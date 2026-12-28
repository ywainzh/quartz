#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
source_dir=$(cd "$(dirname "$0")" && pwd)
binary=${1:?Usage: install-backend.sh COMPILED_LINUX_BINARY}
[[ -f "$binary" ]] || { echo 'Compiled backend is missing' >&2; exit 1; }
id quartz-backend >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin quartz-backend
install -d -m 0755 /opt/quartz-backend/bin
install -d -m 0700 -o quartz-backend -g quartz-backend /var/lib/quartz-backend
install -d -m 0700 /opt/quartz-backend/backups
install -m 0755 -o root -g root "$binary" /opt/quartz-backend/bin/quartz-backend
if [[ ! -f /var/lib/quartz-backend/quartz.sqlite ]]; then
    password_file=/root/quartz-bootstrap/admin-password
    [[ -s "$password_file" ]] || { echo 'Missing protected bootstrap password file' >&2; exit 1; }
    runuser -u quartz-backend -- /opt/quartz-backend/bin/quartz-backend --data /var/lib/quartz-backend --set-password < "$password_file"
fi
install -m 0644 "$source_dir/quartz-backend.service" /etc/systemd/system/quartz-backend.service
install -m 0755 "$source_dir/restart-backend.sh" /usr/local/bin/quartz-restart-backend
printf 'quartz-deploy ALL=(root) NOPASSWD: /usr/local/bin/quartz-restart-backend ""\n' > /etc/sudoers.d/quartz-backend
chmod 0440 /etc/sudoers.d/quartz-backend
visudo -cf /etc/sudoers.d/quartz-backend
systemctl daemon-reload
systemctl enable --now quartz-backend
curl --retry 10 --retry-connrefused --retry-delay 1 -fsS http://127.0.0.1:8090/healthz >/dev/null
if [[ ! -f /opt/quartz-backend/backups/nginx-before-go.conf ]]; then
    cp -a /etc/nginx/sites-available/quartz-private.conf /opt/quartz-backend/backups/nginx-before-go.conf
fi
install -m 0644 "$source_dir/nginx-go.conf" /etc/nginx/sites-available/quartz-private.conf
if ! nginx -t; then
    cp -a /opt/quartz-backend/backups/nginx-before-go.conf /etc/nginx/sites-available/quartz-private.conf
    exit 1
fi
systemctl reload nginx
echo 'Go backend installed. Verify login and sharing before stopping legacy Authelia/Redis.'
