#!/usr/bin/env bash
# ARTEX install script: 1) all-Docker  2) local build & run
set -euo pipefail
cd "$(cd "$(dirname "$0")" && pwd)"

info(){ printf '\033[36m[*]\033[0m %s\n' "$*"; }
ok(){   printf '\033[32m[+]\033[0m %s\n' "$*"; }
warn(){ printf '\033[33m[!]\033[0m %s\n' "$*"; }
die(){  printf '\033[31m[x]\033[0m %s\n' "$*" >&2; exit 1; }
ask(){  local p="$1" d="${2:-}" a; read -rp "$p${d:+ [$d]}: " a; echo "${a:-$d}"; }
rand(){ head -c 18 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24; }

# ── Build identity: keep .env and the binary in step with the checkout ─────────
BUILD_VERSION="dev"
BUILD_REVISION=""

# set_env replaces KEY=... in .env (or appends it) without touching other lines.
set_env(){
  local key="$1" value="$2" tmp
  tmp="$(mktemp)"
  awk -v k="$key" -v v="$value" '
    $0 ~ "^" k "=" { print k "=" v; found=1; next }
    { print }
    END { if (!found) print k "=" v }
  ' .env > "$tmp"
  chmod --reference=.env "$tmp" 2>/dev/null || true
  mv "$tmp" .env
}

# stamp_version records the commit the image or binary is built from. Without it
# docker-compose.yml passes ARTEX_VERSION=dev and every local install reports the
# same meaningless version in the UI and the startup banner.
stamp_version(){
  if ! command -v git >/dev/null 2>&1 || ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    warn "not a git working copy: leaving ARTEX_VERSION in .env unchanged"
    return 0
  fi
  BUILD_VERSION="$(git describe --tags --always --dirty 2>/dev/null || git rev-parse --short HEAD)"
  BUILD_REVISION="$(git rev-parse HEAD 2>/dev/null || true)"
  if [ -f .env ]; then
    set_env ARTEX_VERSION "$BUILD_VERSION"
    [ -n "$BUILD_REVISION" ] && set_env ARTEX_REVISION "$BUILD_REVISION"
  fi
  ok "Build identity: ${BUILD_VERSION}${BUILD_REVISION:+ (${BUILD_REVISION:0:12})}"
}
# normalize_env rewrites a CRLF .env as LF. A Windows checkout with
# core.autocrlf=true materializes CRLF, and every value then carries a trailing
# \r: compose reports an empty required variable and PostgreSQL receives a
# password with a stray CR. One conversion keeps the rest of the script simple.
normalize_env(){
  [ -f .env ] || return 0
  grep -q $'\r' .env 2>/dev/null || return 0
  sed -i.bak 's/\r$//' .env && rm -f .env.bak
  ok ".env converted from CRLF to LF"
}

# json_str prints $1 as a JSON string literal: backslash, double quote and the
# control characters read -r can return are escaped.
json_str(){
  local s="$1"
  s="${s//\\/\\\\}"; s="${s//\"/\\\"}"
  s="${s//$'\t'/\\t}"; s="${s//$'\r'/\\r}"
  printf '"%s"' "$s"
}
# check_port dies unless $1 is 1-65535 with no leading zero: Docker reads 05432 as
# 5432 but config.json rejects it, and 0 makes Docker pick a port config.json lacks.
check_port(){
  case "$1" in
    (''|*[!0-9]*|0*) die "port must be a number from 1 to 65535: $1" ;;
  esac
  { [ "${#1}" -le 5 ] && [ "$1" -le 65535 ]; } || die "port must be a number from 1 to 65535: $1"
}
# sed_repl escapes $1 for the replacement side of s|...|...|: \, | and &.
sed_repl(){ printf '%s' "$1" | sed 's/[\\|&]/\\&/g'; }

# ── docker / compose environment check / auto-install ─────────
COMPOSE_CMD=()
detect_compose(){
  local ver
  if docker compose version >/dev/null 2>&1; then
    COMPOSE_CMD=(docker compose)
    return 0
  elif command -v docker-compose >/dev/null 2>&1; then
    ver="$(docker-compose --version 2>/dev/null || true)"
    if [[ "$ver" =~ version[[:space:]]+v?([2-9]|[1-9][0-9]+)\. ]]; then
      COMPOSE_CMD=(docker-compose)
      return 0
    fi
  fi
  return 1
}

ensure_docker(){
  local need_compose="${1:-1}"
  if command -v docker >/dev/null 2>&1; then
    if [ "$need_compose" = "0" ]; then
      ok "docker detected"; return
    fi
    if detect_compose; then
      ok "docker and ${COMPOSE_CMD[*]} detected"; return
    fi
    die "docker detected, but Compose v2 ('docker compose' plugin or standalone 'docker-compose' v2) was not found; install Docker Compose v2 and retry: https://docs.docker.com/compose/install/"
  fi
  warn "docker not detected"
  case "$(uname -s)" in
    Linux)
      if [ "$(ask 'Install Docker automatically? (y/n)' y)" = y ]; then
        install_docker_linux
        sudo usermod -aG docker "$USER" || true
        if [ "$need_compose" != "0" ]; then
          if ! detect_compose; then
            if sudo docker compose version >/dev/null 2>&1; then
              COMPOSE_CMD=(docker compose)
            else
              die "docker installed but Compose v2 ('docker compose' or standalone 'docker-compose' v2) is unavailable; install Compose v2 and retry"
            fi
          fi
        fi
        ok "Docker installed (re-login required for the group change to take effect)"
      else
        die "please install docker yourself and retry"
      fi ;;
    Darwin) die "on macOS please install Docker Desktop: https://www.docker.com/products/docker-desktop/" ;;
    *)      die "please install docker yourself and retry" ;;
  esac
}

# install_docker_linux uses get.docker.com only on the distros it supports. That
# script keys its repo URL off /etc/os-release ID + codename, so on derivatives
# such as Kali it writes a repo for a nonexistent release (debian kali-rolling)
# and leaves apt broken. Other apt-based distros get the distro's own packages.
install_docker_linux(){
  local id="" id_like=""
  if [ -r /etc/os-release ]; then
    id="$(. /etc/os-release && echo "${ID:-}")"
    id_like="$(. /etc/os-release && echo "${ID_LIKE:-}")"
  fi
  case "$id" in
    ubuntu|debian|raspbian|centos|fedora|rhel|sles)
      curl -fsSL https://get.docker.com | sh
      return ;;
  esac
  command -v apt-get >/dev/null 2>&1 \
    || die "automatic Docker install is not supported on '${id:-unknown}'; please install docker + the compose plugin yourself and retry"
  info "'${id:-unknown}' (like: ${id_like:-n/a}) is not supported by get.docker.com; installing from the distro's apt repos"
  # Drop a broken repo left by an earlier get.docker.com run (it fails every apt update).
  # Match the URI and the distro id anywhere in the file: in a one-line .list entry
  # they share a line, but in a deb822 .sources file the URIs and Suites fields are
  # on separate lines. -w keeps "kali" matching inside "kali-rolling".
  local f
  for f in /etc/apt/sources.list.d/docker.list /etc/apt/sources.list.d/docker.sources; do
    if [ -n "$id" ] && [ -f "$f" ] \
      && grep -qF "download.docker.com/linux/debian" "$f" 2>/dev/null \
      && grep -qwF "$id" "$f" 2>/dev/null; then
      warn "removing broken Docker repo $f"
      sudo rm -f "$f"
    fi
  done
  sudo apt-get update
  sudo apt-get install -y docker.io
  # The compose v2 package name varies across Debian derivatives; take the first that exists.
  local p
  for p in docker-compose-plugin docker-compose-v2 docker-compose; do
    if apt-cache madison "$p" 2>/dev/null | grep -q .; then
      sudo apt-get install -y "$p" && break
    fi
  done
  # docker.io only suggests buildx on some releases, and the image build needs it.
  for p in docker-buildx-plugin docker-buildx; do
    if apt-cache madison "$p" 2>/dev/null | grep -q .; then
      sudo apt-get install -y "$p" && break
    fi
  done
  # Kali (and some others) don't start services on package install.
  if command -v systemctl >/dev/null 2>&1; then
    sudo systemctl enable --now docker || true
  fi
}

# The Dockerfile uses --platform=$BUILDPLATFORM, which needs BuildKit. Without the
# buildx plugin Compose only warns, falls back to the legacy builder and fails on
# the first FROM with 'failed to parse platform'.
ensure_buildx(){
  docker buildx version >/dev/null 2>&1 && return
  case "$(uname -s)" in
    Darwin) die "docker buildx not detected; the image build needs it. Docker Desktop includes it; with Homebrew's docker CLI (e.g. Colima) run 'brew install docker-buildx' and register the plugin as its caveats describe" ;;
    *)      die "docker buildx not detected; the image build needs it. Install docker-buildx-plugin (Docker's repo) or docker-buildx (distro repo) and retry" ;;
  esac
}

# DOCKER_HOST_OS is used by install_local to refuse a local build off Linux.
DOCKER_HOST_OS="$(uname -s)"

# ensure_docker_engine refuses an unreachable container engine before any image
# is built. The single-container deployment mounts no host Docker socket, so no
# further engine checks are needed.
ensure_docker_engine(){
  local info
  if ! info="$(docker info 2>&1)"; then
    warn "the Docker engine is not reachable:"
    printf '%s\n' "$info" | sed 's/^/      /' >&2
    die "start Docker (or add your user to the docker group and log in again), then rerun this script"
  fi
}

# ── 1) All-Docker ───────────────────────────────
install_docker(){
  ensure_docker
  ensure_buildx
  ensure_docker_engine
  normalize_env
  if [ ! -f .env ]; then
    cp .env.example .env 2>/dev/null || true
    local pw key
    pw="$(ask 'Postgres password (press Enter to generate randomly)' "$(rand)")"
    key="$(ask 'ANTHROPIC_API_KEY (may be empty, configure later in the UI)' '')"
    sed -i.bak "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(sed_repl "$pw")|" .env
    sed -i.bak "s|^ANTHROPIC_API_KEY=.*|ANTHROPIC_API_KEY=$(sed_repl "$key")|" .env
    rm -f .env.bak
    normalize_env
    ok ".env generated (POSTGRES_PASSWORD set)"
  else
    info "reusing existing .env"
  fi
  stamp_version
  info "building the panel image from this checkout..."
  "${COMPOSE_CMD[@]}" build artex
  info "starting..."
  "${COMPOSE_CMD[@]}" up -d
  ok "started → http://localhost:8787"
  info "view logs: ${COMPOSE_CMD[*]} logs -f artex"
}

# ── 2) Local build & run ──────────────────────────────
install_local(){
  # The binary refuses to start (fail-closed isolation self-test) unless it can run
  # agent processes as the unprivileged executor, which needs Linux and root.
  if [ "$DOCKER_HOST_OS" != Linux ]; then
    die "a local build only runs on Linux (the agent isolation self-test needs it); on $DOCKER_HOST_OS choose 1) All-Docker, or run this script inside WSL2"
  fi
  if [ "$(id -u)" != "0" ]; then
    warn "not running as root: ./artex will stop at start-up with 'agent isolation self-test failed'; rerun with sudo (see INSTALL.md, Troubleshooting)"
  fi
  echo "Database setup:"
  echo "  1) Connect to an existing PostgreSQL"
  echo "  2) Start a PostgreSQL with Docker (requires docker)"
  case "$(ask 'Choose' 1)" in
    2)
      ensure_docker 0
      local pw port
      pw="$(ask 'Postgres password (press Enter for random)' "$(rand)")"
      port="$(ask 'Host port for PostgreSQL (pick another if 5432 is taken)' 5432)"
      check_port "$port"
      local pg_id
      pg_id="$(docker create --name artex-pg -p "127.0.0.1:${port}:5432" \
        -e POSTGRES_USER=artex -e POSTGRES_PASSWORD="$pw" -e POSTGRES_DB=artex \
        -v artex-pg:/var/lib/postgresql/data postgres:16-alpine)" \
        || die "could not create PostgreSQL; if an artex-pg container already exists, remove it or reuse it via option 1"
      if ! docker start "$pg_id" >/dev/null; then
        # Remove by ID: only the container this run created, which would block the rerun.
        docker rm "$pg_id" >/dev/null
        die "could not start PostgreSQL; if port ${port} is in use, rerun and pick another"
      fi
      DB_HOST=127.0.0.1 DB_PORT="$port" DB_USER=artex DB_PASS="$pw" DB_NAME=artex DB_SSL=disable ;;
    *)
      DB_HOST="$(ask 'Database host' 127.0.0.1)"
      DB_PORT="$(ask 'Port' 5432)"
      DB_USER="$(ask 'User' artex)"
      DB_PASS="$(ask 'Password' '')"
      DB_NAME="$(ask 'Database name' artex)"
      DB_SSL="$(ask 'sslmode (disable/require)' disable)" ;;
  esac

  # generate config.json (string values JSON-escaped: a password may contain " or \)
  check_port "$DB_PORT"
  cat > config.json <<JSON
{
  "database": {
    "host": $(json_str "$DB_HOST"),
    "port": ${DB_PORT},
    "user": $(json_str "$DB_USER"),
    "password": $(json_str "$DB_PASS"),
    "dbname": $(json_str "$DB_NAME"),
    "sslmode": $(json_str "$DB_SSL")
  }
}
JSON
  # config.json carries the database password: never leave it group/world readable.
  chmod 600 config.json
  ok "config.json generated (mode 0600)"

  # go environment check
  command -v go >/dev/null 2>&1 || die "Go not detected; please install Go (>=1.26) first: https://go.dev/dl/"
  ok "Go: $(go version)"
  stamp_version
  LDFLAGS="-X main.version=${BUILD_VERSION}"
  [ -n "${BUILD_REVISION}" ] && LDFLAGS="${LDFLAGS} -X main.revision=${BUILD_REVISION}"

  # embedding the frontend requires node to produce the static assets
  if command -v npm >/dev/null 2>&1; then
    info "building frontend static assets..."
    ( cd web && npm ci --ignore-scripts && npm run build:static )
    rm -rf server/webui/dist && mkdir -p server/webui && cp -r web/out server/webui/dist
    info "compiling embedded single binary..."
    CGO_ENABLED=0 go build -tags embedui -trimpath -ldflags "${LDFLAGS}" -o artex ./cmd/artex
  else
    warn "npm not detected: building a backend WITHOUT the embedded frontend (run npm run dev separately for the frontend)"
    CGO_ENABLED=0 go build -ldflags "${LDFLAGS}" -o artex ./cmd/artex
  fi
  ok "build complete → ./artex"

  info "starting... (Ctrl-C to exit)"
  ./artex
}

echo "=============================="
echo "  ARTEX Install"
echo "  1) All-Docker install"
echo "  2) Run locally (go build)"
echo "=============================="
case "$(ask 'Choose' 1)" in
  1) install_docker ;;
  2) install_local ;;
  *) die "invalid choice" ;;
esac
