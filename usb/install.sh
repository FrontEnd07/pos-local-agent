#!/bin/sh
set -eu

[ "$(id -u)" -eq 0 ] || { echo "Запустите: sudo sh install.sh" >&2; exit 1; }

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
PACKAGE="$(find "$SCRIPT_DIR" -maxdepth 1 -type f -name 'odoo-pos-agent_*_amd64.deb' | sort | tail -n 1)"
[ -n "$PACKAGE" ] || { echo "Пакет odoo-pos-agent не найден рядом с install.sh" >&2; exit 1; }
[ -f "$SCRIPT_DIR/start-odoo-pos-kiosk.sh" ] || { echo "Файл запуска киоска не найден" >&2; exit 1; }

KIOSK_USER="${SUDO_USER:-}"
if [ -z "$KIOSK_USER" ] || [ "$KIOSK_USER" = "root" ]; then
    printf 'Имя пользователя кассы: '
    IFS= read -r KIOSK_USER
fi
id "$KIOSK_USER" >/dev/null 2>&1 || { echo "Пользователь $KIOSK_USER не найден" >&2; exit 1; }

echo "Устанавливаем POS Local Agent..."
if ! apt-get install -y "$PACKAGE"; then
    apt-get --fix-broken install -y
    apt-get install -y "$PACKAGE"
fi

KIOSK_HOME="$(getent passwd "$KIOSK_USER" | cut -d: -f6)"
KIOSK_GROUP="$(id -gn "$KIOSK_USER")"
install -d -o "$KIOSK_USER" -g "$KIOSK_GROUP" -m 0755 \
    "$KIOSK_HOME/.local/bin" "$KIOSK_HOME/.config/autostart"
install -o "$KIOSK_USER" -g "$KIOSK_GROUP" -m 0755 \
    "$SCRIPT_DIR/start-odoo-pos-kiosk.sh" \
    "$KIOSK_HOME/.local/bin/start-odoo-pos-kiosk.sh"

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
sleep 2
curl -fsS http://127.0.0.1:17861/healthz >/dev/null

echo
echo "Готово. Перезагрузите кассу."
echo "Сервисный PIN первоначальной настройки: 00000"
echo "В мастере потребуется адрес Odoo и одноразовый код подключения."
