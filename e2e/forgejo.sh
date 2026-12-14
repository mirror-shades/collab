#!/usr/bin/env bash
# Start a throwaway Forgejo on 127.0.0.1 for the end-to-end tests.
#
# Usage:
#   eval "$(bash e2e/forgejo.sh [workdir])"
#   go test -tags e2e -run E2E -count=1 -v ./internal/app
#
# Linux only (x86_64 or arm64): Forgejo ships Linux binaries only.
#
# Environment:
#   FORGEJO_PORT     port to listen on (default 3000)
#   FORGEJO_VERSION  version to download, e.g. 11.0.1 (default: latest release)
#   FORGEJO_BIN      use this forgejo binary instead of downloading one
#
# workdir defaults to a new mktemp -d folder. The downloaded binary is cached
# in <workdir>/bin. Re-running with the same workdir stops the server already
# running there, wipes its state (database, repositories, LFS, logs, config)
# and starts a fresh one, so every run begins from an empty forge with only the
# e2e-admin user; the cached binary is kept.
#
# stdout carries only the `export` lines (so eval works); everything else goes
# to stderr. When $GITHUB_ENV is set the two variables are also appended there.
set -euo pipefail

say() { echo "==> $*" >&2; }
die() { echo "forgejo.sh: $*" >&2; exit 1; }

[ "$(uname -s)" = Linux ] || die "Forgejo only ships Linux binaries; run this on Linux (or in a Linux VM/container)"

case "$(uname -m)" in
  x86_64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) die "unsupported architecture: $(uname -m)" ;;
esac

for tool in curl git sha256sum; do
  command -v "$tool" >/dev/null || die "$tool is required"
done

PORT="${FORGEJO_PORT:-3000}"
WORK="${1:-}"
if [ -z "$WORK" ]; then
  WORK="$(mktemp -d)"
fi
mkdir -p "$WORK"
WORK="$(cd "$WORK" && pwd)"
URL="http://127.0.0.1:${PORT}"
CONF="$WORK/app.ini"
PIDFILE="$WORK/forgejo.pid"
STDLOG="$WORK/forgejo-stdout.log"

say "workdir $WORK"

# --- stop a server left running in this workdir ------------------------------
if [ -f "$PIDFILE" ]; then
  old="$(cat "$PIDFILE")"
  if [ -n "$old" ] && kill -0 "$old" 2>/dev/null; then
    say "stopping the Forgejo already running here (pid $old)"
    kill "$old" 2>/dev/null || true
    for _ in $(seq 1 30); do
      kill -0 "$old" 2>/dev/null || break
      sleep 0.5
    done
    if kill -0 "$old" 2>/dev/null; then
      kill -9 "$old" 2>/dev/null || true
    fi
  fi
  rm -f "$PIDFILE"
fi

if curl -fsS -o /dev/null --max-time 2 "$URL/api/v1/version" 2>/dev/null; then
  die "something else is already answering on $URL; stop it or set FORGEJO_PORT"
fi

# Fresh state every run; only the cached binary in bin/ survives.
rm -rf "$WORK/data" "$WORK/repositories" "$WORK/lfs" "$WORK/log" "$WORK/custom" "$CONF" "$STDLOG"
mkdir -p "$WORK/bin" "$WORK/data" "$WORK/repositories" "$WORK/lfs" "$WORK/log"

# --- binary -------------------------------------------------------------------
if [ -n "${FORGEJO_BIN:-}" ]; then
  [ -x "$FORGEJO_BIN" ] || die "FORGEJO_BIN=$FORGEJO_BIN is not an executable file"
  BIN="$FORGEJO_BIN"
  say "using $BIN"
else
  VERSION="${FORGEJO_VERSION:-}"
  VERSION="${VERSION#v}"
  if [ -z "$VERSION" ]; then
    TAG="$(curl -fsSL https://codeberg.org/api/v1/repos/forgejo/forgejo/releases/latest \
      | sed -n 's/.*"tag_name":"\([^"]*\)".*/\1/p' | head -n1)"
    VERSION="${TAG#v}"
    [ -n "$VERSION" ] || die "could not find the latest Forgejo version (set FORGEJO_VERSION)"
  fi
  NAME="forgejo-${VERSION}-linux-${ARCH}"
  BIN="$WORK/bin/$NAME"
  if [ -x "$BIN" ]; then
    say "Forgejo $VERSION (cached)"
  else
    say "downloading Forgejo $VERSION ($ARCH)"
    BASE="https://codeberg.org/forgejo/forgejo/releases/download/v${VERSION}/${NAME}"
    curl -fsSL -o "$BIN.part" "$BASE"
    curl -fsSL -o "$BIN.sha256" "$BASE.sha256"
    want="$(awk '{print $1; exit}' "$BIN.sha256")"
    got="$(sha256sum "$BIN.part" | awk '{print $1}')"
    if [ -z "$want" ] || [ "$want" != "$got" ]; then
      rm -f "$BIN.part"
      die "checksum mismatch for $NAME (want ${want:-nothing}, got $got)"
    fi
    say "checksum ok"
    chmod 0755 "$BIN.part"
    mv "$BIN.part" "$BIN"
  fi
fi

# Every forgejo command gets the same work path and config.
fj() { "$BIN" "$@" --work-path "$WORK" --config "$CONF"; }

# --- config -------------------------------------------------------------------
RUN_USER="$(whoami)"
ROOT_LINE=""
if [ "$(id -u)" -eq 0 ]; then
  # Forgejo refuses to run as root unless told otherwise (containers often are).
  say "running as root: allowing it for this throwaway instance"
  ROOT_LINE="I_AM_BEING_UNSAFE_RUNNING_AS_ROOT = true"
  export I_AM_BEING_UNSAFE_RUNNING_AS_ROOT=true
fi

SECRET_KEY="$("$BIN" generate secret SECRET_KEY)"
INTERNAL_TOKEN="$("$BIN" generate secret INTERNAL_TOKEN)"
LFS_JWT_SECRET="$("$BIN" generate secret LFS_JWT_SECRET)"
JWT_SECRET="$("$BIN" generate secret JWT_SECRET)"

cat > "$CONF" <<EOF
APP_NAME = collab-e2e
RUN_USER = ${RUN_USER}
RUN_MODE = prod
WORK_PATH = ${WORK}
${ROOT_LINE}

[server]
PROTOCOL = http
HTTP_ADDR = 127.0.0.1
HTTP_PORT = ${PORT}
ROOT_URL = ${URL}/
DOMAIN = 127.0.0.1
APP_DATA_PATH = ${WORK}/data
DISABLE_SSH = true
START_SSH_SERVER = false
LFS_START_SERVER = true
LFS_JWT_SECRET = ${LFS_JWT_SECRET}
OFFLINE_MODE = true

[database]
DB_TYPE = sqlite3
PATH = ${WORK}/data/forgejo.db

[repository]
ROOT = ${WORK}/repositories
DEFAULT_BRANCH = main

[lfs]
PATH = ${WORK}/lfs

[security]
INSTALL_LOCK = true
SECRET_KEY = ${SECRET_KEY}
INTERNAL_TOKEN = ${INTERNAL_TOKEN}

[oauth2]
JWT_SECRET = ${JWT_SECRET}

[service]
DISABLE_REGISTRATION = true

[mailer]
ENABLED = false

[log]
MODE = file
LEVEL = Warn
ROOT_PATH = ${WORK}/log

[log.file]
FILE_NAME = forgejo.log
EOF
chmod 0600 "$CONF"

# --- start --------------------------------------------------------------------
say "starting Forgejo on $URL"
nohup "$BIN" web --work-path "$WORK" --config "$CONF" >"$STDLOG" 2>&1 </dev/null &
echo $! >"$PIDFILE"
PID="$(cat "$PIDFILE")"

show_logs() {
  echo "---- $STDLOG (tail) ----" >&2
  tail -n 50 "$STDLOG" >&2 2>/dev/null || true
  echo "---- $WORK/log/forgejo.log (tail) ----" >&2
  tail -n 50 "$WORK/log/forgejo.log" >&2 2>/dev/null || true
}

ready=""
for _ in $(seq 1 120); do
  if ! kill -0 "$PID" 2>/dev/null; then
    show_logs
    die "Forgejo exited during startup"
  fi
  if curl -fsS -o /dev/null --max-time 2 "$URL/api/v1/version" 2>/dev/null; then
    ready=1
    break
  fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  show_logs
  kill "$PID" 2>/dev/null || true
  die "Forgejo did not answer $URL/api/v1/version within 60s"
fi
say "Forgejo is up: $(curl -fsS "$URL/api/v1/version")"

# --- admin user and token -----------------------------------------------------
PASSWORD="$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')"
fj admin user create --admin --username e2e-admin --email e2e-admin@example.com \
  --password "$PASSWORD" --must-change-password=false >&2
TOKEN="$(fj admin user generate-access-token --username e2e-admin \
  --token-name e2e --scopes all --raw | tail -n1 | tr -d '[:space:]')"
[ -n "$TOKEN" ] || die "could not create an access token for e2e-admin"
say "site admin e2e-admin created with an all-scopes token"

# --- output -------------------------------------------------------------------
if [ -n "${GITHUB_ENV:-}" ]; then
  {
    echo "COLLAB_E2E_FORGE_URL=$URL"
    echo "COLLAB_E2E_ADMIN_TOKEN=$TOKEN"
  } >>"$GITHUB_ENV"
fi
echo "export COLLAB_E2E_FORGE_URL=$URL"
echo "export COLLAB_E2E_ADMIN_TOKEN=$TOKEN"

{
  echo
  echo "Forgejo is running (pid $PID), workdir $WORK"
  echo "  logs: $WORK/log/forgejo.log and $STDLOG"
  echo "  stop: kill \$(cat $PIDFILE)"
} >&2
