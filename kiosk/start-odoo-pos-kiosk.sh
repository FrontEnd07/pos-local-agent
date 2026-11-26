#!/bin/sh
set -eu

LOCAL_AGENT_ORIGIN="http://127.0.0.1:17861"
PROFILE_DIR="$HOME/.config/odoo-pos-chrome"
LOG_DIR="$HOME/.local/state/odoo-pos"

mkdir -p "$PROFILE_DIR" "$LOG_DIR"

if command -v google-chrome-stable >/dev/null 2>&1; then
    CHROME="$(command -v google-chrome-stable)"
elif command -v chromium-browser >/dev/null 2>&1; then
    CHROME="$(command -v chromium-browser)"
elif command -v chromium >/dev/null 2>&1; then
    CHROME="$(command -v chromium)"
else
    echo "Google Chrome or Chromium is required" >&2
    exit 1
fi

# The desktop session may start before systemd has opened the local gateway.
# Never let that boot race leave the register on its wallpaper.
until HEALTH_JSON="$(curl -fsS --max-time 1 "$LOCAL_AGENT_ORIGIN/healthz" 2>/dev/null)"; do
    sleep 1
done

if printf '%s' "$HEALTH_JSON" | grep -q '"setup_required":true'; then
    POS_URL="$LOCAL_AGENT_ORIGIN/bootstrap"
else
    POS_START_PATH="$(printf '%s' "$HEALTH_JSON" | sed -n 's/.*"pos_start_path":"\([^"]*\)".*/\1/p')"
    [ -n "$POS_START_PATH" ] || POS_START_PATH="/pos/ui/1/login"
    POS_URL="$LOCAL_AGENT_ORIGIN$POS_START_PATH"
fi

while :; do
    "$CHROME" \
        --kiosk \
        --no-first-run \
        --no-default-browser-check \
        --password-store=basic \
        --use-mock-keychain \
        --disable-gpu \
        --disable-session-crashed-bubble \
        --disable-translate \
        --remote-debugging-address=127.0.0.1 \
        --remote-debugging-port=9222 \
        --overscroll-history-navigation=0 \
        --autoplay-policy=no-user-gesture-required \
        --user-data-dir="$PROFILE_DIR" \
        "$POS_URL" >>"$LOG_DIR/chromium.log" 2>&1 || true
    sleep 2
done
