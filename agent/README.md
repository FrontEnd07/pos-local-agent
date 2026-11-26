# Odoo POS Local Agent 0.5.0

Go-служба для Linux-кассы. Агент слушает `127.0.0.1:17861`, кеширует POS и
хранит оплаченные заказы в локальной SQLite-очереди до подтверждённой отправки
в центральный Odoo.

## Сборка и тесты

```bash
go test ./...
make deb VERSION=0.5.0
```

Готовый пакет: `dist/odoo-pos-agent_0.5.0_amd64.deb`.

Универсальный комплект для флешки:

```bash
make usb VERSION=0.5.0
```

Результат: `dist/POS-Agent/`.

## Первоначальная настройка

После установки и перезагрузки браузер открывает локальный мастер. Сервисный
PIN — `00000`. Пользователь вводит адрес Odoo и одноразовый код из меню
**Торговая точка → Конфигурация → Подключить кассу**. Идентификатор, POS и
секрет выдаются сервером автоматически.

## Диагностика

```bash
curl http://127.0.0.1:17861/healthz
curl http://127.0.0.1:17861/v1/queue
curl http://127.0.0.1:17861/v1/hardware
sudo systemctl status odoo-pos-agent
sudo journalctl -u odoo-pos-agent -f
```

Данные хранятся в `/var/lib/odoo-pos-agent/`. Не удаляйте `outbox.sqlite` и
`pos-cache` на рабочей кассе.

Полная инструкция: [../docs/installation-ru.md](../docs/installation-ru.md).
