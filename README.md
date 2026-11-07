# POS Local Agent для Odoo 20

Необязательное расширение для Odoo POS. Оно добавляет на Linux-моноблоке
локальный Go-агент с SQLite-очередью: оплаченный чек сначала сохраняется на
кассе, а затем агент идемпотентно отправляет его в центральный Odoo.

```text
Odoo POS в браузере -> 127.0.0.1:17861 -> SQLite -> центральный Odoo
```

Штатный offline POS Odoo продолжает работать без этого проекта. Агент нужен
только там, где требуется отдельный локальный буфер чеков и фоновая повторная
синхронизация, независимая от Chrome.

## Состав проекта

- `odoo_addons/pos_local_agent/` — модуль для Odoo 20 и JavaScript-компонент
  POS `local_agent_validation.js`.
- `agent/` — Go-служба, SQLite outbox, тесты, systemd-описание и сборка `.deb`.
- `docs/architecture.md` — архитектура и HTTP-контракт.

## Быстрая установка

### 1. Установить модуль в Odoo

Скопируйте `odoo_addons/pos_local_agent` в каталог из `addons_path` вашего
Odoo. Например:

```bash
sudo cp -r odoo_addons/pos_local_agent /opt/odoo/custom-addons/
sudo systemctl restart odoo
```

В Odoo включите режим разработчика, затем откройте **Приложения** →
**Обновить список приложений** → найдите **POS Local Agent** → **Установить**.

### 2. Создать секрет кассы в Odoo

Для каждого моноблока нужен свой `agent_id` и длинный случайный секрет.

Откройте **Настройки → Технические → Параметры → Системные параметры** и
создайте запись:

```text
Ключ:     pos_local_agent.store-001-pos-001.secret
Значение: <длинный случайный секрет>
```

`store-001-pos-001` — пример идентификатора кассы. Секрет не должен попадать
в Git, браузер или сообщения кассиру.

### 3. Собрать `.deb` пакет

На Linux-машине с Go **1.23+** и `dpkg-deb`:

```bash
cd agent
go test ./...
make deb VERSION=0.1.0
```

Готовый пакет: `dist/odoo-pos-agent_0.1.0_amd64.deb`.

### 4. Установить агент на Ubuntu-моноблок

```bash
sudo apt install ./odoo-pos-agent_0.1.0_amd64.deb
sudoedit /etc/odoo-pos-agent/config.json
```

Пример минимальной конфигурации:

```json
{
  "listen_address": "127.0.0.1:17861",
  "database_path": "/var/lib/odoo-pos-agent/outbox.sqlite",
  "central_url": "https://odoo.example.com",
  "agent_id": "store-001-pos-001",
  "shared_secret": "тот-же-секрет-что-в-odoo",
  "allowed_origins": ["https://odoo.example.com"]
}
```

- `central_url` — адрес центрального Odoo, доступный с моноблока.
- `allowed_origins` — точный адрес, по которому кассир открывает POS в Chrome.
- Не добавляйте в `allowed_origins` `*` или завершающий `/`.

Защитите настройки и запустите службу:

```bash
sudo chown root:odoo-pos-agent /etc/odoo-pos-agent/config.json
sudo chmod 0640 /etc/odoo-pos-agent/config.json
sudo systemctl enable --now odoo-pos-agent
systemctl status odoo-pos-agent
curl http://127.0.0.1:17861/healthz
```

Ожидаемый ответ:

```json
{"ok":true}
```

## Проверка после установки

Проведите одну тестовую продажу и проверьте очередь:

```bash
curl http://127.0.0.1:17861/v1/queue
sudo journalctl -u odoo-pos-agent -f
```

Отключите сеть, создайте и оплатите чек, убедитесь, что `pending` больше нуля.
Закройте и снова откройте Chrome, восстановите сеть. В Odoo должен появиться
ровно один заказ, а `pending` должен вернуться к нулю.

Не удаляйте `/var/lib/odoo-pos-agent/outbox.sqlite`, пока в очереди есть
`pending`-чеки.

## Отключение агента

Если агент временно не используется, остановите службу:

```bash
sudo systemctl stop odoo-pos-agent
```

Также отключите или удалите модуль **POS Local Agent** в Odoo; иначе его
JavaScript-компонент корректно заблокирует оплату, не получив подтверждения
надёжного сохранения. После этого работает штатный offline POS Odoo.

## Статус

Это MVP для пилотного внедрения. Перед эксплуатацией протестируйте на реальном
моноблоке: отключение сети, закрытие Chrome, перезагрузку и восстановление
питания.
