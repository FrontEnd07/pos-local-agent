#!/bin/sh
set -eu

usage() {
    cat <<'EOF'
Usage:
  sudo ./deploy/install-agent.sh \
    --package ./agent/dist/odoo-pos-agent_0.4.2_amd64.deb \
    --kiosk-user tc

After installation the touchscreen opens the first-run setup wizard.

For an unattended preconfigured installation, additionally pass:
  --central-url http://192.168.50.1:18069
  --store-number 1
  --agent-id store-001-pos-001
  --pos-config-id 1
  [--scanner-id 05e0:1200]
  [--secret-file /run/secrets/pos-agent]

The device secret is requested interactively and is not printed.
EOF
}

PACKAGE=""
CENTRAL_URL=""
AGENT_ID=""
POS_CONFIG_ID=""
KIOSK_USER=""
SECRET_FILE=""
SCANNER_ID=""
STORE_NUMBER=""

while [ "$#" -gt 0 ]; do
    case "$1" in
        --package) PACKAGE="$2"; shift 2 ;;
        --central-url) CENTRAL_URL="$2"; shift 2 ;;
        --store-number) STORE_NUMBER="$2"; shift 2 ;;
        --agent-id) AGENT_ID="$2"; shift 2 ;;
        --pos-config-id) POS_CONFIG_ID="$2"; shift 2 ;;
        --kiosk-user) KIOSK_USER="$2"; shift 2 ;;
        --secret-file) SECRET_FILE="$2"; shift 2 ;;
        --scanner-id) SCANNER_ID="$2"; shift 2 ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown argument: $1" >&2; usage >&2; exit 2 ;;
    esac
done

[ "$(id -u)" -eq 0 ] || { echo "Run with sudo" >&2; exit 1; }
[ -f "$PACKAGE" ] || { echo "Package not found: $PACKAGE" >&2; exit 1; }
[ -n "$KIOSK_USER" ] || { echo "--kiosk-user is required" >&2; exit 1; }
id "$KIOSK_USER" >/dev/null 2>&1 || { echo "User not found: $KIOSK_USER" >&2; exit 1; }

CONFIG_TMP=""
cleanup() {
    stty echo 2>/dev/null || true
    [ -z "$CONFIG_TMP" ] || rm -f "$CONFIG_TMP"
}
trap cleanup EXIT HUP INT TERM

if [ -n "$CENTRAL_URL" ]; then
    [ -n "$STORE_NUMBER" ] || { echo "--store-number is required with --central-url" >&2; exit 1; }
    [ -n "$AGENT_ID" ] || { echo "--agent-id is required with --central-url" >&2; exit 1; }
    [ -n "$POS_CONFIG_ID" ] || { echo "--pos-config-id is required with --central-url" >&2; exit 1; }
    case "$CENTRAL_URL" in
        http://*|https://*) ;;
        *) echo "central URL must start with http:// or https://" >&2; exit 1 ;;
    esac
    echo "$CENTRAL_URL" | grep -Eq '^[A-Za-z0-9:/._-]+$' || { echo "central URL contains unsupported characters" >&2; exit 1; }
    echo "$STORE_NUMBER" | grep -Eq '^[0-9]+$' || { echo "store number must be numeric" >&2; exit 1; }
    echo "$AGENT_ID" | grep -Eq '^[A-Za-z0-9._-]+$' || { echo "agent ID contains unsupported characters" >&2; exit 1; }
    echo "$POS_CONFIG_ID" | grep -Eq '^[0-9]+$' || { echo "POS config ID must be numeric" >&2; exit 1; }
fi
if [ -n "$SCANNER_ID" ]; then
    echo "$SCANNER_ID" | grep -Eqi '^[0-9a-f]{4}:[0-9a-f]{4}$' || { echo "scanner ID must use VID:PID format, for example 05e0:1200" >&2; exit 1; }
    SCANNER_MATCHERS="[\"$SCANNER_ID\"]"
else
    SCANNER_MATCHERS="[]"
fi

if [ -z "$CENTRAL_URL" ]; then
    SHARED_SECRET=""
elif [ -n "$SECRET_FILE" ]; then
    [ -f "$SECRET_FILE" ] || { echo "Secret file not found: $SECRET_FILE" >&2; exit 1; }
    SHARED_SECRET="$(tr -d '\r\n' <"$SECRET_FILE")"
else
    printf 'Device secret (minimum 32 URL-safe characters): '
    stty -echo
    IFS= read -r SHARED_SECRET
    stty echo
    printf '\n'
fi
if [ -n "$CENTRAL_URL" ]; then
    echo "$SHARED_SECRET" | grep -Eq '^[A-Za-z0-9_-]{32,}$' || { echo "Invalid secret format" >&2; exit 1; }
fi

PACKAGE_CONTROL="$(dpkg-deb -f "$PACKAGE")"
PACKAGE_NAME="$(printf '%s\n' "$PACKAGE_CONTROL" | sed -n 's/^Package: //p' | head -n 1)"
PACKAGE_VERSION="$(printf '%s\n' "$PACKAGE_CONTROL" | sed -n 's/^Version: //p' | head -n 1)"
[ -n "$PACKAGE_NAME" ] && [ -n "$PACKAGE_VERSION" ] || { echo "Cannot read package metadata" >&2; exit 1; }
INSTALLED_VERSION="$(dpkg-query -W -f='${Version}' "$PACKAGE_NAME" 2>/dev/null || true)"
if [ "$INSTALLED_VERSION" = "$PACKAGE_VERSION" ]; then
    echo "$PACKAGE_NAME $PACKAGE_VERSION is already installed."
elif ! apt-get install -y "$PACKAGE"; then
    echo "APT could not resolve this terminal's existing dependencies; trying direct package installation." >&2
    dpkg -i "$PACKAGE"
fi

if [ -n "$CENTRAL_URL" ]; then
  CONFIG_TMP="$(mktemp)"
  cat >"$CONFIG_TMP" <<EOF
{
  "configured": true,
  "store_number": $STORE_NUMBER,
  "register_number": $POS_CONFIG_ID,
  "listen_address": "127.0.0.1:17861",
  "database_path": "/var/lib/odoo-pos-agent/outbox.sqlite",
  "cache_directory": "/var/lib/odoo-pos-agent/pos-cache",
  "pos_start_path": "/pos/ui/$POS_CONFIG_ID/login",
  "central_url": "$CENTRAL_URL",
  "agent_id": "$AGENT_ID",
  "shared_secret": "$SHARED_SECRET",
  "scanner_matchers": $SCANNER_MATCHERS,
  "allowed_origins": ["http://127.0.0.1:17861"]
}
EOF
  install -o odoo-pos-agent -g odoo-pos-agent -m 0640 "$CONFIG_TMP" /var/lib/odoo-pos-agent/config.json
fi

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
REPO_DIR="$(dirname "$SCRIPT_DIR")"
KIOSK_HOME="$(getent passwd "$KIOSK_USER" | cut -d: -f6)"
KIOSK_GROUP="$(id -gn "$KIOSK_USER")"
install -d -o "$KIOSK_USER" -g "$KIOSK_GROUP" -m 0755 "$KIOSK_HOME/.local/bin" "$KIOSK_HOME/.config/autostart"
install -o "$KIOSK_USER" -g "$KIOSK_GROUP" -m 0755 "$REPO_DIR/kiosk/start-odoo-pos-kiosk.sh" "$KIOSK_HOME/.local/bin/start-odoo-pos-kiosk.sh"
cat >"$KIOSK_HOME/.config/autostart/odoo-pos.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Odoo POS
Exec=$KIOSK_HOME/.local/bin/start-odoo-pos-kiosk.sh
Terminal=false
StartupNotify=false
X-GNOME-Autostart-enabled=true
EOF
chown "$KIOSK_USER:$KIOSK_GROUP" "$KIOSK_HOME/.config/autostart/odoo-pos.desktop"
chmod 0644 "$KIOSK_HOME/.config/autostart/odoo-pos.desktop"

systemctl daemon-reload
systemctl enable --now odoo-pos-agent.service
systemctl restart odoo-pos-agent.service

sleep 1
curl -fsS http://127.0.0.1:17861/healthz >/dev/null
if [ -z "$CENTRAL_URL" ]; then
    echo "First-run PIN: http://127.0.0.1:17861/bootstrap (PIN 00000)"
else
    echo "POS URL: http://127.0.0.1:17861/pos/ui/$POS_CONFIG_ID/login"
fi
echo "Reboot the terminal after the first successful online POS load."
