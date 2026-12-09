#!/usr/bin/env bash
# Update the join server on the VM in one go, from a git checkout of collab:
#
#   cd ~/collab && bash deploy/update-server.sh
#
# It pulls, builds, installs the binary where the service runs it, clears
# out leftovers from older setups, restarts, and shows the log.
set -euo pipefail

HERE="$(cd "$(dirname "$0")/.." && pwd)"
BIN=/opt/collab-server/collab-server
ENV_FILE=/etc/collab-server.env
cd "$HERE"

# Pull, then start over with the script just pulled. Bash reads a script
# as it runs it, so carrying on in this one after the pull would run part
# of the old file and part of the new one. The whole if-block is read
# before any of it runs, so the exec happens even when this file changed.
if [ -z "${COLLAB_UPDATE_PULLED:-}" ]; then
  echo "==> pulling"
  git pull --ff-only
  COLLAB_UPDATE_PULLED=1 exec bash "$HERE/deploy/update-server.sh" "$@"
fi

echo "==> building"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
go build -o "$tmp" ./cmd/collab-server

echo "==> installing $BIN"
sudo install -d /opt/collab-server
sudo install -m 0755 "$tmp" "$BIN"

echo "==> clearing leftovers"
# stray builds next to the checkout or in home: the service never runs these
for f in "$HERE/collab-server" "$HOME/collab-server"; do
  if [ -f "$f" ]; then rm -f "$f" && echo "   removed $f"; fi
done
# the service unit from this checkout, in case it changed
sudo install -m 0644 "$HERE/deploy/collab-server.service" /etc/systemd/system/collab-server.service
# one-game setting from before games lived in an organization
if sudo grep -q '^COLLAB_REPO_URL=' "$ENV_FILE"; then
  org="$(sudo sed -n 's#^COLLAB_REPO_URL=.*/\([^/]*\)/[^/]*$#\1#p' "$ENV_FILE")"
  sudo sed -i '/^COLLAB_REPO_URL=/d' "$ENV_FILE"
  echo "   removed COLLAB_REPO_URL from $ENV_FILE"
  if ! sudo grep -q '^COLLAB_ORG=' "$ENV_FILE" && [ -n "$org" ]; then
    echo "COLLAB_ORG=$org" | sudo tee -a "$ENV_FILE" >/dev/null
    echo "   set COLLAB_ORG=$org (the owner of the old game, so it stays listed)"
  fi
fi
# art generation: the setting exists (empty = off) so it is easy to find
if ! sudo grep -q '^PIXELLAB_TOKEN=' "$ENV_FILE"; then
  printf '%s\n' "# the studio's Pixel Lab API token (pixellab.ai/account); empty = art off" 'PIXELLAB_TOKEN=' \
    | sudo tee -a "$ENV_FILE" >/dev/null
  echo "   added an empty PIXELLAB_TOKEN to $ENV_FILE; fill it in to turn art on"
fi
if ! sudo grep -q '^FAL_KEY=' "$ENV_FILE"; then
  printf '%s\n' "# the studio's fal.ai API key (fal.ai/dashboard/keys); empty = sound off" 'FAL_KEY=' \
    | sudo tee -a "$ENV_FILE" >/dev/null
  echo "   added an empty FAL_KEY to $ENV_FILE; fill it in to turn sound, music and voices on"
fi
# Caddy: keep /etc/caddy/Caddyfile the same as deploy/Caddyfile, so every
# route this server answers (/api/check, /api/refresh, /api/assets/*, ...)
# reaches it. Rendered for this host, like setup-forgejo.sh does; the old
# file is kept next to it and put back if Caddy rejects the new one.
CADDYFILE=/etc/caddy/Caddyfile
host="$(sudo sed -n 's#^COLLAB_PUBLIC_URL=\(https\?://\)\?\([^/:]*\).*#\2#p' "$ENV_FILE" | tail -n1)"
if [ -z "$host" ]; then
  echo "   note: COLLAB_PUBLIC_URL is not set in $ENV_FILE; leaving $CADDYFILE alone"
elif ! sudo test -f "$CADDYFILE"; then
  echo "   note: no $CADDYFILE; run setup-forgejo.sh first"
else
  want="$(mktemp)"
  sed "s/__HOST__/${host}/g" "$HERE/deploy/Caddyfile" > "$want"
  if sudo cmp -s "$want" "$CADDYFILE"; then
    rm -f "$want"
  else
    backup="$CADDYFILE.bak-$(date +%Y%m%d-%H%M%S)"
    echo "   updating $CADDYFILE (old one kept as $backup):"
    sudo diff -u "$CADDYFILE" "$want" | sed 's/^/     /' || true
    sudo cp -p "$CADDYFILE" "$backup"
    sudo install -m 0644 "$want" "$CADDYFILE"
    rm -f "$want"
    if sudo caddy validate --config "$CADDYFILE" --adapter caddyfile >/dev/null 2>&1 \
        && sudo systemctl reload caddy; then
      echo "   caddy reloaded"
    else
      sudo cp -p "$backup" "$CADDYFILE"
      sudo systemctl reload caddy || true
      echo "   caddy rejected the new file; put the old one back. Check: sudo caddy validate --config $CADDYFILE" >&2
    fi
  fi
fi
sudo grep -q '^COLLAB_ORG=' "$ENV_FILE" || echo "   note: COLLAB_ORG is not set; using the default organization \"games\""

# `collab-invite` makes an invite as the service user with the service's
# settings, so invites land in the data folder the server reads.
sudo tee /usr/local/bin/collab-invite >/dev/null <<EOF
#!/usr/bin/env bash
# the settings file is root-only: read it as root, then run as the service user
exec sudo bash -c 'set -a; . $ENV_FILE; set +a; cd /; exec runuser -u collab -- $BIN invite "\$@"' collab-invite "\$@"
EOF
sudo chmod 0755 /usr/local/bin/collab-invite
# `collab-assets report` and `collab-assets balance`, the same way
sudo tee /usr/local/bin/collab-assets >/dev/null <<EOF
#!/usr/bin/env bash
exec sudo bash -c 'set -a; . $ENV_FILE; set +a; cd /; exec runuser -u collab -- $BIN assets "\$@"' collab-assets "\$@"
EOF
sudo chmod 0755 /usr/local/bin/collab-assets

echo "==> restarting"
sudo systemctl daemon-reload
sudo systemctl restart collab-server
sleep 2
sudo journalctl -u collab-server -n 5 --no-pager
if systemctl is-active --quiet collab-server; then
  echo "==> running. Make an invite with: collab-invite"
else
  echo "==> not running; the log above says why" >&2
  exit 1
fi
