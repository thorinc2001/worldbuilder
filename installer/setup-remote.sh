#!/usr/bin/env bash
# World Builder Remote setup, for a 64-bit Linux computer with Docker.
# The readable part is below. The long block at the end is the zipped source code.
set -euo pipefail

say()  { printf '\n\033[1;32m%s\033[0m\n' "$*"; }
trap 'printf "\n\033[1;31mSetup stopped\033[0m at line %s: %s\n" "$LINENO" "$BASH_COMMAND" >&2' ERR
stop() { printf '\n\033[1;31mSetup stopped:\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(uname -s)" = Linux ] || stop "run this on the Linux computer that has Docker."
case "$(uname -m)" in x86_64|amd64) ;; *) stop "Mojang only makes its server for Intel and AMD processors, not $(uname -m).";; esac
command -v docker >/dev/null || stop "Docker isn't installed."
if docker info >/dev/null 2>&1; then DOCKER=(docker); else echo "Docker needs administrator rights here."; DOCKER=(sudo docker); "${DOCKER[@]}" info >/dev/null || stop "Docker isn't running."; fi
"${DOCKER[@]}" compose version >/dev/null 2>&1 || stop "the Docker Compose plugin is missing (package docker-compose-plugin or docker-compose-v2)."
command -v sha256sum >/dev/null && command -v base64 >/dev/null && command -v tar >/dev/null || stop "sha256sum, base64 and tar are needed."

DIR="${WB_DIR:-$HOME/worldbuilder-remote}"
export WB_PORT="${WB_PORT:-8765}"

# Finding the time zone must never stop the setup. On some computers /etc/timezone is missing,
# or is an empty folder that Docker made by accident.
find_zone() {
  local z=""
  if command -v timedatectl >/dev/null; then z="$(timedatectl show -p Timezone --value 2>/dev/null || true)"; fi
  if [ -z "$z" ] && [ -L /etc/localtime ]; then z="$(readlink /etc/localtime 2>/dev/null | sed -n 's|.*/zoneinfo/||p' || true)"; fi
  if [ -z "$z" ] && [ -f /etc/timezone ]; then z="$(head -n 1 /etc/timezone 2>/dev/null || true)"; fi
  if [[ "$z" =~ ^[A-Za-z0-9_+/-]+$ ]]; then echo "$z"; else echo "America/Chicago"; fi
}
export TZ="${TZ:-$(find_zone)}"

say "[1 of 4] Unpacking the source code into $DIR"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
line="$(grep -an '^#WORLDBUILDER-SOURCE ' "$0" | tail -1 | cut -d: -f1)" || stop "this file is incomplete. Copy it again."
want="$(sed -n "${line}p" "$0" | cut -d' ' -f2)"
tail -n +"$((line + 1))" "$0" | base64 -d > "$tmp/src.tgz" 2>/dev/null || stop "this file is damaged. Copy it again."
[ "$(sha256sum "$tmp/src.tgz" | cut -d' ' -f1)" = "$want" ] || stop "this file is damaged. Copy it again."
mkdir -p "$DIR"
tar -xzf "$tmp/src.tgz" -C "$DIR"
cd "$DIR"
printf 'TZ=%s\nWB_PORT=%s\n' "$TZ" "$WB_PORT" > .env

first=no; name=""; pw=""
if ! "${DOCKER[@]}" volume inspect worldbuilder-data >/dev/null 2>&1; then
  first=yes
  say "Make the first parent login. You'll type it into World Builder on your PC."
  while [ -z "$name" ]; do read -rp "Username: " name; done
  while :; do
    read -rsp "Password (at least 8 characters): " pw; echo
    [ "${#pw}" -ge 8 ] || { echo "That's too short."; continue; }
    read -rsp "Type it again: " again; echo
    [ "$pw" = "$again" ] && break; echo "Those don't match."
  done
fi

say "[2 of 4] Building the container (a few minutes the first time)"
"${DOCKER[@]}" compose build

if [ $first = yes ]; then
  say "[3 of 4] Saving your login"
  # The password goes in through standard input and is stored only as a hash.
  if ! printf '%s\n' "$pw" | "${DOCKER[@]}" compose run --rm --no-deps -T worldbuilder set-login "$name" parent; then
    "${DOCKER[@]}" volume rm worldbuilder-data >/dev/null 2>&1 || true
    stop "that login couldn't be saved. Run this again and pick another."
  fi
else
  say "[3 of 4] Keeping your logins, servers and worlds"
fi

say "[4 of 4] Starting"
"${DOCKER[@]}" compose up -d
for _ in $(seq 1 30); do
  "${DOCKER[@]}" logs worldbuilder 2>&1 | grep -q 'Security code' && break; sleep 1
done
"${DOCKER[@]}" logs worldbuilder 2>&1 | grep -q 'Security code' || { "${DOCKER[@]}" logs --tail 20 worldbuilder; stop "the container didn't start. The lines above say why."; }

say "Done! In World Builder on your PC, choose Remote Servers > Connect to a Server."
"${DOCKER[@]}" logs worldbuilder 2>&1 | grep -E '^(Address|Security code)' | tail -2
if command -v ufw >/dev/null && sudo -n ufw status 2>/dev/null | grep -q '^Status: active'; then
  echo; echo "This computer's firewall (ufw) is on. Allow your home network, for example:"
  echo "  sudo ufw allow from 192.168.0.0/16 to any port $WB_PORT proto tcp"
  echo "  sudo ufw allow from 192.168.0.0/16 to any port 19132:19160 proto tcp"
  echo "  sudo ufw allow from 192.168.0.0/16 to any port 19132:19160 proto udp"
  echo "  sudo ufw allow from 192.168.0.0/16 to any port 7551 proto udp"
fi
exit 0
