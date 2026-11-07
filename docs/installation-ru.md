# Быстрая установка POS Local Agent

Инструкция рассчитана на чистую установку **Odoo 20** и кассовый моноблок
**Ubuntu/Linux**. Агент необязателен: обычный offline POS Odoo продолжает
работать и без него. Устанавливайте агент, если нужен независимый SQLite-буфер
чеков на самом моноблоке.

## Что будет установлено

```text
Odoo POS в браузере -> агент на кассе -> SQLite -> центральный Odoo
```

Агент слушает только `127.0.0.1:17861`. Внешний доступ к этому порту не нужен.

## 1. Установить модуль в Odoo

На сервере Odoo скопируйте папку `odoo_addons/pos_local_agent` в каталог,
который указан в `addons_path` Odoo. Например:

```bash
sudo cp -r odoo_addons/pos_local_agent /opt/odoo/custom-addons/
sudo systemctl restart odoo
```

В Odoo включите режим разработчика, откройте **Приложения**, нажмите
**Обновить список приложений**, найдите **POS Local Agent** и установите его.

## 2. Создать секрет устройства в Odoo

Для каждого моноблока нужен отдельный `agent_id` и длинный случайный секрет.

В Odoo откройте **Настройки → Технические → Параметры → Системные параметры**
и создайте параметр:

```text
Ключ:     pos_local_agent.store-001-pos-001.secret
Значение: <длинный случайный секрет>
```

Замените `store-001-pos-001` на идентификатор вашей кассы. Никому не
передавайте значение секрета и не добавляйте его в Git.

## 3. Собрать пакет агента

На Linux-машине с Go **1.23+** и `dpkg-deb`:

```bash
cd agent
go test ./...
make deb VERSION=0.1.0
```

Появится файл:

```text
dist/odoo-pos-agent_0.1.0_amd64.deb
```

Его можно скопировать на любой Ubuntu-моноблок той же архитектуры.

## 4. Установить агент на моноблок

Скопируйте `.deb` на моноблок и выполните:

```bash
sudo apt install ./odoo-pos-agent_0.1.0_amd64.deb
sudoedit /etc/odoo-pos-agent/config.json
```

Минимальный пример конфигурации:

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

`central_url` — адрес центрального Odoo, доступный с моноблока.
`allowed_origins` — точный адрес, который кассир вводит в Chrome для POS.
Не добавляйте завершающий `/` и не используйте `*`.

Защитите файл конфигурации и запустите службу:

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

## 5. Проверить очередь

После тестовой продажи:

```bash
curl http://127.0.0.1:17861/v1/queue
sudo journalctl -u odoo-pos-agent -f
```

Если нет связи с центральным Odoo, `pending` может быть больше нуля. После
восстановления сети он должен вернуться к нулю, а `synced` увеличиться.

## Перед реальным запуском

1. Проверьте одну обычную продажу.
2. Отключите сеть, проведите продажу и убедитесь, что она появилась в `pending`.
3. Закройте и снова откройте Chrome.
4. Восстановите сеть и убедитесь, что в Odoo создан ровно один заказ.
5. Не удаляйте `/var/lib/odoo-pos-agent/outbox.sqlite`, пока есть `pending`.

Если агент временно не нужен, остановите службу `sudo systemctl stop
odoo-pos-agent` и отключите/удалите модуль **POS Local Agent** в Odoo. Для
штатного offline POS Odoo агент не требуется.
