#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$ROOT_DIR/backend"
FRONTEND_DIR="$ROOT_DIR/frontend"
DIST_DIR="$BACKEND_DIR/dist"

MODE="run"
FORCE_BUILD=0
OPEN_BROWSER=1
USE_AIR=1
PASSTHROUGH_ARGS=()
DEV_ARGS=()

usage() {
  cat <<'EOF'
DubDesk Studio — единый скрипт запуска

Использование:
  ./start.sh [опции проекта] [-- аргументы dubdesk]

Режимы:
  (по умолчанию)      Запускает готовый или локально собранный бинарь и открывает браузер
  --build             Принудительно пересобирает фронтенд и бэкенд перед запуском
  --dev               Запускает одновременно Vite (HMR) и Go-бэкенд (с Air live-reload, если установлен)

Удобные опции:
  --lan               Слушать на 0.0.0.0:8080 (для подключения друзей по локальной сети)
  --https             Включить встроенный самоподписанный HTTPS (нужно для микрофонов по LAN)
  --no-open           Не открывать браузер автоматически
  --no-air            Запускать Go в --dev без Air live-reload (обычный go run)
  --addr HOST:PORT    Задать адрес и порт вручную (по умолчанию 127.0.0.1:8080)
  --data-dir DIR      Папка БД и проектов (по умолчанию .dubdesk-data)
  --ffmpeg-path PATH  Явный путь к ffmpeg или папке bin/
  -h, --help          Показать эту справку
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -h | --help)
      usage
      exit 0
      ;;
    --dev)
      MODE="dev"
      shift
      ;;
    --build)
      FORCE_BUILD=1
      shift
      ;;
    --no-open)
      OPEN_BROWSER=0
      shift
      ;;
    --no-air)
      USE_AIR=0
      shift
      ;;
    --https | --self-signed-https)
      PASSTHROUGH_ARGS+=("--self-signed-https")
      DEV_ARGS+=("--self-signed-https")
      shift
      ;;
    --)
      shift
      PASSTHROUGH_ARGS+=("$@")
      DEV_ARGS+=("$@")
      break
      ;;
    *)
      PASSTHROUGH_ARGS+=("$1")
      DEV_ARGS+=("$1")
      shift
      ;;
  esac
done

export CGO_ENABLED=0
if [[ -z "${DUBDESK_DATA_DIR:-}" ]]; then
  export DUBDESK_DATA_DIR="$ROOT_DIR/.dubdesk-data"
fi

# Prefer tools on PATH; fall back to mise shims if available.
run_go() {
  if command -v go >/dev/null 2>&1; then
    go "$@"
  elif command -v mise >/dev/null 2>&1; then
    mise exec -- go "$@"
  else
    echo "Ошибка: не найден Go (установите Go 1.25+ или выполните 'mise install' / 'nix develop')." >&2
    exit 1
  fi
}

run_pnpm() {
  if command -v pnpm >/dev/null 2>&1; then
    pnpm "$@"
  elif command -v mise >/dev/null 2>&1; then
    mise exec -- pnpm "$@"
  else
    echo "Ошибка: не найден pnpm (установите pnpm или выполните 'mise install' / 'nix develop')." >&2
    exit 1
  fi
}

run_air() {
  if command -v air >/dev/null 2>&1; then
    air "$@"
  elif command -v mise >/dev/null 2>&1 && mise which air >/dev/null 2>&1; then
    mise exec -- air "$@"
  else
    return 1
  fi
}

has_air() {
  if [[ "${DUBDESK_NO_AIR:-0}" == "1" || "$USE_AIR" -eq 0 ]]; then
    return 1
  fi
  command -v air >/dev/null 2>&1 || (command -v mise >/dev/null 2>&1 && mise which air >/dev/null 2>&1)
}

open_browser_once() {
  local url="$1"
  if command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$url" >/dev/null 2>&1 &
  elif command -v open >/dev/null 2>&1; then
    open "$url" >/dev/null 2>&1 &
  fi
}

# Ensure FFmpeg is discoverable for both dev tools and packaged runs (including NixOS).
ensure_ffmpeg_in_path() {
  if command -v ffmpeg >/dev/null 2>&1 && command -v ffprobe >/dev/null 2>&1; then
    return 0
  fi
  if [[ -d /nix/store ]]; then
    local candidate=""
    for dir in /nix/store/*-ffmpeg*-bin/bin; do
      if [[ -x "$dir/ffmpeg" && -x "$dir/ffprobe" ]]; then
        if [[ "$dir" != *"-headless-"* ]]; then
          candidate="$dir"
        elif [[ -z "$candidate" ]]; then
          candidate="$dir"
        fi
      fi
    done
    if [[ -n "$candidate" ]]; then
      export PATH="$candidate:$PATH"
      return 0
    fi
  fi
  return 1
}

build_all() {
  echo "==> Сборка фронтенда..."
  (
    cd "$FRONTEND_DIR"
    if [[ ! -d node_modules ]]; then
      run_pnpm install --frozen-lockfile
    fi
    run_pnpm run build
  )
  rm -rf "$BACKEND_DIR/cmd/dubdesk/dist"
  mkdir -p "$BACKEND_DIR/cmd/dubdesk/dist"
  touch "$BACKEND_DIR/cmd/dubdesk/dist/.keep"
  cp -R "$FRONTEND_DIR/dist/." "$BACKEND_DIR/cmd/dubdesk/dist/"

  echo "==> Сборка Go-бинаря..."
  mkdir -p "$DIST_DIR"
  (
    cd "$BACKEND_DIR"
    run_go build -trimpath -ldflags='-s -w' -o "$DIST_DIR/dubdesk" ./cmd/dubdesk
  )
}

resolve_host_binary() {
  local os_name arch_name arch_bin="" local_bin="$DIST_DIR/dubdesk"
  os_name="$(uname -s | tr '[:upper:]' '[:lower:]')"
  arch_name="$(uname -m)"
  case "$arch_name" in
    x86_64 | amd64) arch_name="amd64" ;;
    aarch64 | arm64) arch_name="arm64" ;;
  esac
  if [[ "$os_name" == "linux" || "$os_name" == "darwin" ]]; then
    arch_bin="$DIST_DIR/dubdesk-${os_name}-${arch_name}"
  fi

  if [[ -x "$local_bin" && -n "$arch_bin" && -x "$arch_bin" ]]; then
    if [[ "$arch_bin" -nt "$local_bin" ]]; then
      echo "$arch_bin"
    else
      echo "$local_bin"
    fi
    return 0
  fi
  if [[ -x "$local_bin" ]]; then
    echo "$local_bin"
    return 0
  fi
  if [[ -n "$arch_bin" && -x "$arch_bin" ]]; then
    echo "$arch_bin"
    return 0
  fi
  return 1
}

if [[ "$OPEN_BROWSER" -eq 1 ]]; then
  PASSTHROUGH_ARGS+=("--open")
fi

ensure_ffmpeg_in_path || true

if [[ "$MODE" == "dev" ]]; then
  echo "==> Запуск DubDesk Studio в dev-режиме (Vite + Go)..."
  if [[ ! -d "$FRONTEND_DIR/node_modules" ]]; then
    (cd "$FRONTEND_DIR" && run_pnpm install --frozen-lockfile)
  fi

  VITE_PID=""
  GO_PID=""
  # Invoked indirectly via cleanup_dev trap.
  # shellcheck disable=SC2329
  kill_tree() {
    local pid="$1"
    local children=""
    local child=""
    if [[ -z "$pid" ]]; then
      return 0
    fi
    children="$(ps -o pid= --ppid "$pid" 2>/dev/null || pgrep -P "$pid" 2>/dev/null || true)"
    for child in $children; do
      kill_tree "$child"
    done
    kill "$pid" >/dev/null 2>&1 || true
  }

  # Invoked indirectly via EXIT/INT/TERM trap.
  # shellcheck disable=SC2329
  cleanup_dev() {
    trap - EXIT INT TERM
    if [[ -n "$GO_PID" ]] && kill -0 "$GO_PID" >/dev/null 2>&1; then
      kill_tree "$GO_PID"
      wait "$GO_PID" >/dev/null 2>&1 || true
    fi
    if [[ -n "$VITE_PID" ]] && kill -0 "$VITE_PID" >/dev/null 2>&1; then
      kill_tree "$VITE_PID"
      wait "$VITE_PID" >/dev/null 2>&1 || true
    fi
  }
  trap cleanup_dev EXIT INT TERM

  VITE_PORT=""
  for p in $(seq 5173 5189); do
    if ! (echo >/dev/tcp/127.0.0.1/"$p") >/dev/null 2>&1; then
      VITE_PORT="$p"
      break
    fi
  done
  if [[ -z "$VITE_PORT" ]]; then
    echo "Ошибка: не найден свободный IPv4-порт в диапазоне 5173..5189 для Vite dev-сервера." >&2
    exit 1
  fi

  (
    cd "$FRONTEND_DIR"
    if [[ -x "./node_modules/.bin/vite" ]]; then
      ./node_modules/.bin/vite --host 127.0.0.1 --port "$VITE_PORT" --strictPort --bypass-lock
    else
      run_pnpm dev --host 127.0.0.1 --port "$VITE_PORT" --strictPort --bypass-lock
    fi
  ) &
  VITE_PID=$!

  vite_ready=0
  for _ in $(seq 1 100); do
    if ! kill -0 "$VITE_PID" >/dev/null 2>&1; then
      echo "Ошибка: Vite dev-сервер завершился преждевременно." >&2
      exit 1
    fi
    if (echo >/dev/tcp/127.0.0.1/"$VITE_PORT") >/dev/null 2>&1; then
      vite_ready=1
      break
    fi
    sleep 0.25
  done
  if [[ "$vite_ready" -ne 1 ]]; then
    echo "Ошибка: Vite dev-сервер не открыл 127.0.0.1:$VITE_PORT за 25 секунд." >&2
    exit 1
  fi

  cd "$BACKEND_DIR"
  if has_air; then
    echo "==> Бэкенд HMR: Air live-reload (backend/.air.toml) + Vite HMR (http://127.0.0.1:${VITE_PORT})"
    if [[ "$OPEN_BROWSER" -eq 1 ]]; then
      (
        scheme="http"
        for arg in "${DEV_ARGS[@]}"; do
          if [[ "$arg" == "--self-signed-https" ]]; then
            scheme="https"
            break
          fi
        done
        for _ in $(seq 1 120); do
          if (echo >/dev/tcp/127.0.0.1/8080) >/dev/null 2>&1; then
            open_browser_once "${scheme}://127.0.0.1:8080"
            break
          fi
          sleep 0.25
        done
      ) &
    fi
    run_air -- --dev-proxy "http://127.0.0.1:${VITE_PORT}" "${DEV_ARGS[@]}" &
  else
    run_go run ./cmd/dubdesk --dev-proxy "http://127.0.0.1:${VITE_PORT}" "${PASSTHROUGH_ARGS[@]}" &
  fi
  GO_PID=$!
  go_status=0
  wait "$GO_PID" || go_status=$?
  exit "$go_status"
fi

BIN_PATH=""
if [[ "$FORCE_BUILD" -eq 1 ]]; then
  build_all
  BIN_PATH="$DIST_DIR/dubdesk"
else
  BIN_PATH="$(resolve_host_binary || true)"
  if [[ -z "$BIN_PATH" ]]; then
    build_all
    BIN_PATH="$DIST_DIR/dubdesk"
  fi
fi

if ! command -v ffmpeg >/dev/null 2>&1 && command -v nix >/dev/null 2>&1; then
  echo "==> FFmpeg не найден в PATH, пробуем запуск через nix shell nixpkgs#ffmpeg..."
  exec nix shell nixpkgs#ffmpeg -c "$BIN_PATH" "${PASSTHROUGH_ARGS[@]}"
fi

exec "$BIN_PATH" "${PASSTHROUGH_ARGS[@]}"
