#!/usr/bin/env bash
# Install Forgejo + Caddy on a Debian 13 VM.
# Usage: sudo ./deploy/setup-forgejo.sh <public-hostname>
set -euo pipefail

HOSTNAME_ARG="${1:-}"
if [ -z "$HOSTNAME_ARG" ]; then
  read -rp "Public hostname (e.g. mygame.sslip.io): " HOSTNAME_ARG
fi
if [ -z "$HOSTNAME_ARG" ]; then
  echo "a hostname is required" >&2
  exit 1
fi
if [ "$(id -u)" -ne 0 ]; then
  echo "run me with sudo" >&2
  exit 1
fi

HERE="$(cd "$(dirname "$0")" && pwd)"

case "$(uname -m)" in
  x86_64) ARCH=amd64 ;;
  aarch64) ARCH=arm64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

echo "==> packages"
apt-get update
apt-get install -y curl ca-certificates gnupg git

echo "==> caddy"
if ! command -v caddy >/dev/null; then
  install -d -m 0755 /etc/apt/keyrings
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' \
    | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' \
    > /etc/apt/sources.list.d/caddy-stable.list
  apt-get update
  apt-get install -y caddy
fi

echo "==> forgejo user and folders"
id -u forgejo >/dev/null 2>&1 || \
  useradd --system --create-home --home-dir /var/lib/forgejo --shell /bin/bash forgejo
install -d -o forgejo -g forgejo /var/lib/forgejo/data /var/lib/forgejo/repositories /var/lib/forgejo/lfs
install -d -m 0755 /opt/forgejo /etc/forgejo

echo "==> forgejo binary"
if [ ! -x /opt/forgejo/forgejo ]; then
  TAG=$(curl -fsSL https://codeberg.org/api/v1/repos/forgejo/forgejo/releases/latest \
    | sed -n 's/.*"tag_name":"\([^"]*\)".*/\1/p' | head -n1)
  VERSION="${TAG#v}"
  if [ -z "$VERSION" ]; then
    echo "could not find the latest Forgejo version" >&2
    exit 1
  fi
  echo "    version $VERSION"
  curl -fL -o /opt/forgejo/forgejo \
    "https://codeberg.org/forgejo/forgejo/releases/download/v${VERSION}/forgejo-${VERSION}-linux-${ARCH}"
  chmod 0755 /opt/forgejo/forgejo
fi

echo "==> forgejo config"
if [ ! -f /etc/forgejo/app.ini ]; then
  SECRET_KEY=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
  INTERNAL_TOKEN=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
  LFS_JWT=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
  JWT_SECRET=$(head -c 32 /dev/urandom | base64 | tr -d '\n')

  cat > /etc/forgejo/app.ini <<EOF
APP_NAME = collab
RUN_USER = forgejo
RUN_MODE = prod

[server]
PROTOCOL = http
DOMAIN = ${HOSTNAME_ARG}
ROOT_URL = https://${HOSTNAME_ARG}/
HTTP_ADDR = 127.0.0.1
HTTP_PORT = 3000
DISABLE_SSH = true
LFS_START_SERVER = true
LFS_JWT_SECRET = ${LFS_JWT}

[database]
DB_TYPE = sqlite3
PATH = /var/lib/forgejo/data/forgejo.db

[repository]
ROOT = /var/lib/forgejo/repositories

[lfs]
PATH = /var/lib/forgejo/lfs

[security]
INSTALL_LOCK = true
SECRET_KEY = ${SECRET_KEY}
INTERNAL_TOKEN = ${INTERNAL_TOKEN}

[oauth2]
JWT_SECRET = ${JWT_SECRET}

[service]
DISABLE_REGISTRATION = true
EOF
  chown forgejo:forgejo /etc/forgejo/app.ini
  chmod 0600 /etc/forgejo/app.ini
fi

echo "==> services"
install -m 0644 "$HERE/forgejo.service" /etc/systemd/system/forgejo.service
systemctl daemon-reload
systemctl enable --now forgejo

sed "s/__HOST__/${HOSTNAME_ARG}/g" "$HERE/Caddyfile" > /etc/caddy/Caddyfile
systemctl enable caddy
systemctl reload caddy 2>/dev/null || systemctl restart caddy

cat <<EOF

Done. Next steps:

1. Allow ports 80 and 443 (GCP console: VPC network > Firewall, or):
     gcloud compute firewall-rules create allow-http-https --allow tcp:80,tcp:443

2. Give the VM a static IP if you used an sslip.io name, so it does not change.

3. Create your admin account:
     sudo -u forgejo /opt/forgejo/forgejo admin user create \\
       --admin --username <you> --email <you@example.com> \\
       --password '<a strong password>' --must-change-password=false \\
       --config /etc/forgejo/app.ini

4. Open https://${HOSTNAME_ARG}/ , log in, then Settings > Applications >
   Generate token (admin + organization scopes, read and write) for the
   join server. It creates the games organization itself.

5. Deploy the join server (see deploy/README.md).

EOF
