#!/bin/sh
# HostDeck installer for Linux (systemd).
#
#   curl -fsSL https://raw.githubusercontent.com/SAIFontop/HostDeck/main/installer/install.sh | sudo sh
#
# Environment overrides:
#   HOSTDECK_VERSION=1.2.3   install a specific release (default: latest)
#   HOSTDECK_PORT=8420       panel port
#   HOSTDECK_NO_DEPS=1       do not install SteamCMD's 32-bit libraries
#   HOSTDECK_NO_FIREWALL=1   do not touch ufw / firewalld
set -eu

RELEASE_BASE="${HOSTDECK_RELEASE_BASE:-https://github.com/SAIFontop/HostDeck/releases}"
VERSION="${HOSTDECK_VERSION:-latest}"
PORT="${HOSTDECK_PORT:-8420}"
BIN=/usr/local/bin/hostdeck
DATA=/var/lib/hostdeck
SVC_USER=hostdeck
UNIT=/etc/systemd/system/hostdeck.service

say()  { printf '\033[1;35m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "Run as root: curl -fsSL https://raw.githubusercontent.com/SAIFontop/HostDeck/main/installer/install.sh | sudo sh"
[ "$(uname -s)" = "Linux" ] || die "This installer is for Linux. On Windows use install.ps1."
command -v systemctl >/dev/null 2>&1 || die "systemd is required."

case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "Unsupported CPU architecture: $(uname -m) (amd64 and arm64 are supported)." ;;
esac

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
else
  die "curl or wget is required."
fi
command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required (coreutils)."

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM

FILE="hostdeck-linux-$ARCH"
if [ "$VERSION" = latest ]; then DL="$RELEASE_BASE/latest/download"; else DL="$RELEASE_BASE/download/v${VERSION#v}"; fi
URL="$DL/$FILE"
say "Downloading HostDeck ($VERSION, linux/$ARCH)"
fetch "$URL" "$TMP/$FILE" || die "Download failed: $URL"
fetch "$DL/SHA256SUMS" "$TMP/SHA256SUMS" || die "Could not download SHA256SUMS"

say "Verifying SHA256"
EXPECTED=$(awk -v f="$FILE" '{ name=$2; sub(/^\*/, "", name); if (name == f) print $1 }' "$TMP/SHA256SUMS")
[ -n "$EXPECTED" ] || die "$FILE is not listed in SHA256SUMS"
ACTUAL=$(sha256sum "$TMP/$FILE" | awk '{print $1}')
[ "$EXPECTED" = "$ACTUAL" ] || die "Checksum mismatch for $FILE (expected $EXPECTED, got $ACTUAL)"

# SteamCMD (Steam games) needs 32-bit runtime libraries on x86_64.
if [ "${HOSTDECK_NO_DEPS:-}" != "1" ] && [ "$ARCH" = amd64 ]; then
  if command -v apt-get >/dev/null 2>&1; then
    say "Installing SteamCMD dependencies (lib32gcc-s1, ca-certificates)"
    DEBIAN_FRONTEND=noninteractive apt-get update -qq >/dev/null 2>&1 || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq lib32gcc-s1 ca-certificates >/dev/null 2>&1 \
      || DEBIAN_FRONTEND=noninteractive apt-get install -y -qq lib32gcc1 ca-certificates >/dev/null 2>&1 \
      || warn "Could not install lib32gcc-s1; Steam games may fail to install."
  elif command -v dnf >/dev/null 2>&1; then
    say "Installing SteamCMD dependencies (glibc.i686, libstdc++.i686)"
    dnf install -y -q glibc.i686 libstdc++.i686 >/dev/null 2>&1 || warn "Could not install 32-bit libs; Steam games may fail to install."
  elif command -v yum >/dev/null 2>&1; then
    yum install -y -q glibc.i686 libstdc++.i686 >/dev/null 2>&1 || warn "Could not install 32-bit libs; Steam games may fail to install."
  elif command -v pacman >/dev/null 2>&1; then
    warn "On Arch, enable [multilib] and install lib32-gcc-libs for Steam games."
  fi
fi

if ! id "$SVC_USER" >/dev/null 2>&1; then
  say "Creating system user '$SVC_USER'"
  NOLOGIN=$(command -v nologin 2>/dev/null || echo /usr/sbin/nologin)
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --home-dir "$DATA" --no-create-home --shell "$NOLOGIN" "$SVC_USER"
  else
    adduser -S -D -H -h "$DATA" -s "$NOLOGIN" "$SVC_USER"
  fi
fi
mkdir -p "$DATA"
chown "$SVC_USER:" "$DATA"
chmod 750 "$DATA"

WAS_RUNNING=0
if systemctl is-active --quiet hostdeck 2>/dev/null; then
  WAS_RUNNING=1
  say "Stopping the running HostDeck (game servers are stopped gracefully)"
  systemctl stop hostdeck
fi

install -m 0755 "$TMP/$FILE" "$BIN"

say "Writing $UNIT"
cat > "$UNIT" <<UNITEOF
[Unit]
Description=HostDeck game server manager
Documentation=https://github.com/SAIFontop/HostDeck
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SVC_USER
Group=$SVC_USER
Environment=HOME=$DATA
WorkingDirectory=$DATA
ExecStart=$BIN run --data $DATA --addr :$PORT
Restart=on-failure
RestartSec=5
# Give HostDeck time to stop every game server cleanly (they save on stop).
TimeoutStopSec=180
KillMode=mixed
LimitNOFILE=1048576
NoNewPrivileges=true
ProtectSystem=full
PrivateTmp=true

[Install]
WantedBy=multi-user.target
UNITEOF

systemctl daemon-reload
systemctl enable hostdeck >/dev/null 2>&1
systemctl restart hostdeck

if [ "${HOSTDECK_NO_FIREWALL:-}" != "1" ]; then
  if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q "Status: active"; then
    say "Opening port $PORT/tcp in ufw"
    ufw allow "$PORT/tcp" comment "HostDeck panel" >/dev/null
  elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
    say "Opening port $PORT/tcp in firewalld"
    firewall-cmd --quiet --permanent --add-port="$PORT/tcp"
    firewall-cmd --quiet --reload
  fi
fi

sleep 2
if ! systemctl is-active --quiet hostdeck; then
  warn "HostDeck did not start. Logs: journalctl -u hostdeck -n 50 --no-pager"
  exit 1
fi

IPS=$(hostname -I 2>/dev/null || true)
[ -n "$IPS" ] || IPS=$(ip -4 -o addr show scope global 2>/dev/null | awk '{sub(/\/.*/, "", $4); print $4}' | tr '\n' ' ')
echo
if [ "$WAS_RUNNING" = 1 ]; then say "HostDeck updated and running."; else say "HostDeck is installed and running."; fi
echo
echo "  Open the panel:"
for ip in $IPS; do
  case "$ip" in *:*) echo "    http://[$ip]:$PORT" ;; *) echo "    http://$ip:$PORT" ;; esac
done
echo "    http://localhost:$PORT  (on this machine)"
echo
echo "  Data:     $DATA"
echo "  Service:  systemctl status hostdeck   |   logs: journalctl -u hostdeck -f"
echo "  Game server ports are opened per server; on a VPS also allow them in your provider's firewall."
echo
