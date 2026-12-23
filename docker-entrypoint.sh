#!/usr/bin/env bash
# Container entrypoint: prepare the persistent volume, install the Claude Code
# harness in the background on first start, then hand over to the CMD process.
set -euo pipefail

# Fail closed: the public port is served by authproxy, which refuses to start
# without a password. Check here too so the container stops with a clear log
# instead of restarting in a loop without protection.
if [ -z "${ADMIN_PASSWORD:-}" ]; then
  echo "[entrypoint] ADMIN_PASSWORD nao definido. Defina a variavel de ambiente ADMIN_PASSWORD no Coolify (senha de acesso ao T3 Code)." >&2
  exit 1
fi

DATA_DIR="${T3CODE_HOME:-/data}"
APP_UID="$(id -u t3)"
APP_GID="$(id -g t3)"

# Running as root: make sure the volume belongs to the app user (matters for
# bind mounts; Docker named volumes already inherit ownership from the image),
# then re-exec this script as user t3.
if [ "$(id -u)" = "0" ]; then
  mkdir -p "$DATA_DIR" "$DATA_DIR/projects" "$DATA_DIR/.local/bin"
  if [ "$(stat -c %u "$DATA_DIR")" != "$APP_UID" ]; then
    chown -R "${APP_UID}:${APP_GID}" "$DATA_DIR"
  fi
  exec gosu t3 env HOME="$DATA_DIR" T3CODE_HOME="$DATA_DIR" "$0" "$@"
fi

mkdir -p "$DATA_DIR/projects" "$DATA_DIR/.local/bin"

# Claude Code cannot be redistributed inside the image (Anthropic's license),
# so it is installed from Anthropic's installer on first start, into the
# volume (/data/.local/bin/claude). This runs in the background so the server
# starts immediately; T3 Code picks the CLI up once it is on PATH.
# T3 Code's own "Set up" button (Settings -> Providers -> Claude Code) also
# installs it if this background install did not finish or failed.
if ! command -v claude >/dev/null 2>&1; then
  ( install-claude-code > "${DATA_DIR}/claude-install.log" 2>&1 & )
fi

exec "$@"
