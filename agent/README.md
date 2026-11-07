# Odoo POS Local Agent

Локальная служба для Ubuntu-моноблока. Она слушает только `127.0.0.1:17861`, сохраняет каждый переданный POS-заказ в SQLite и отправляет его в центральный Odoo по одному.

## Сборка пакета

На Ubuntu с Go 1.23+ и `dpkg-deb`:

```bash
cd agent
make deb VERSION=0.1.0
```

Результат: `dist/odoo-pos-agent_0.1.0_amd64.deb`.

## Установка на моноблоке

```bash
sudo apt install ./odoo-pos-agent_0.1.0_amd64.deb
sudoedit /etc/odoo-pos-agent/config.json
sudo systemctl restart odoo-pos-agent
systemctl status odoo-pos-agent
curl http://127.0.0.1:17861/healthz
```

Файл конфигурации содержит идентификатор кассы, URL центрального Odoo и выданный при регистрации общий секрет. Права файла должны оставаться `0640 root:odoo-pos-agent`.

## Эксплуатация

```bash
sudo journalctl -u odoo-pos-agent -f
curl http://127.0.0.1:17861/v1/queue
sudo systemctl restart odoo-pos-agent
```

SQLite-очередь: `/var/lib/odoo-pos-agent/outbox.sqlite`. Не удаляйте её при наличии `pending`-записей.

## Перед пилотом

1. В Odoo установить addon `pos_local_agent`.
2. Завести секрет для `agent_id` в параметрах системы или через будущий экран регистрации.
3. Указать точный origin POS в `allowed_origins`.
4. Проверить, что обычная и повторная отправка одного UUID дают один заказ в Odoo.

POS JavaScript-компонент находится в `../odoo_addons/pos_local_agent/` и
подключается asset-манифестом модуля. Для пилота включайте его только после
проверки агента, секрета устройства и очереди на отдельной кассе.
