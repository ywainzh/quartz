#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
source_dir=$(cd "$(dirname "$0")" && pwd)
auth_root=/opt/quartz-auth
bootstrap=/root/quartz-bootstrap
install -d -m 0700 "$auth_root/secrets" "$auth_root/config" "$auth_root/data" "$auth_root/redis" "$auth_root/backups"
install -m 0644 "$source_dir/compose.yaml" "$auth_root/compose.yaml"
install -m 0600 "$source_dir/authelia.yaml" "$auth_root/config/configuration.yml"
for secret in session storage; do
    if [[ ! -s "$auth_root/secrets/$secret" ]]; then
        openssl rand -hex 32 > "$auth_root/secrets/$secret"
        chmod 0600 "$auth_root/secrets/$secret"
    fi
done
cd "$auth_root"
docker compose pull
if [[ ! -s "$auth_root/config/users_database.yml" ]]; then
    [[ -s "$bootstrap/admin-password" ]] || { echo 'Missing protected bootstrap password file' >&2; exit 1; }
    password_hash=$(docker run --rm "$(python3 -c "import re; print(re.search(r'image: (.+)', open('compose.yaml').read()).group(1))")" authelia crypto hash generate argon2 --password "$(cat "$bootstrap/admin-password")" | sed -n 's/^Digest: //p')
    [[ "$password_hash" == '$argon2id$'* ]] || { echo 'Password hashing failed' >&2; exit 1; }
    printf 'users:\n  admin:\n    displayname: "管理员"\n    password: "%s"\n    email: ""\n    groups: [admins]\n' "$password_hash" > "$auth_root/config/users_database.yml"
    chmod 0600 "$auth_root/config/users_database.yml"
fi
docker compose run --rm --no-deps authelia authelia validate-config --config /config/configuration.yml
docker compose up -d
for attempt in $(seq 1 30); do
    if curl -fsS http://127.0.0.1:9091/api/health > /dev/null; then break; fi
    sleep 2
done
curl -fsS http://127.0.0.1:9091/api/health > /dev/null
id quartz-deploy > /dev/null 2>&1 || useradd --create-home --shell /bin/bash quartz-deploy
install -d -m 0755 -o quartz-deploy -g quartz-deploy /srv/quartz /srv/quartz/releases
install -d -m 0700 -o quartz-deploy -g quartz-deploy /home/quartz-deploy/.ssh
if ! grep -qF "$(cat "$bootstrap/deploy-key.pub")" /home/quartz-deploy/.ssh/authorized_keys 2>/dev/null; then
    printf 'restrict %s\n' "$(cat "$bootstrap/deploy-key.pub")" >> /home/quartz-deploy/.ssh/authorized_keys
fi
chown quartz-deploy:quartz-deploy /home/quartz-deploy/.ssh/authorized_keys
chmod 0600 /home/quartz-deploy/.ssh/authorized_keys
install -m 0755 "$source_dir/activate-release.sh" /usr/local/bin/quartz-activate-release
tar -czf "$auth_root/backups/nginx-$(date +%Y%m%dT%H%M%S).tgz" -C /etc nginx
install -d -m 0755 /var/www/letsencrypt
nginx_target=/etc/nginx/sites-available/quartz-private.conf
if [[ ! -s /etc/letsencrypt/live/obsidian.0222999.xyz/fullchain.pem ]]; then
    install -m 0644 "$source_dir/nginx-http.conf" "$nginx_target"
    ln -sfn "$nginx_target" /etc/nginx/sites-enabled/quartz-private.conf
    nginx -t
    systemctl reload nginx
    certbot certonly --webroot -w /var/www/letsencrypt --cert-name obsidian.0222999.xyz \
        -d obsidian.0222999.xyz -d auth.obsidian.0222999.xyz --non-interactive --agree-tos --register-unsafely-without-email
fi
install -m 0644 "$source_dir/nginx.conf" "$nginx_target"
ln -sfn "$nginx_target" /etc/nginx/sites-enabled/quartz-private.conf
nginx -t
systemctl reload nginx
install -d -m 0755 /etc/letsencrypt/renewal-hooks/deploy
printf '#!/bin/sh\nnginx -t && systemctl reload nginx\n' > /etc/letsencrypt/renewal-hooks/deploy/quartz-nginx-reload
chmod 0755 /etc/letsencrypt/renewal-hooks/deploy/quartz-nginx-reload
rm -f "$bootstrap/admin-password"
echo 'Authentication, HTTPS and deployment account configured'
