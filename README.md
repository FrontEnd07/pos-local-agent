# POS Local Agent for Odoo 20

Optional durable-offline extension for Odoo Point of Sale. It complements the
built-in POS browser queue with a local Go service and SQLite outbox on a
Linux cash-register monoblock.

## What is included

- `odoo_addons/pos_local_agent/` — Odoo 20 addon and POS JavaScript component.
- `agent/` — Go service that writes paid orders to SQLite before the POS
  finishes payment validation, then sends them idempotently to Odoo.
- `agent/debian/` and `agent/systemd/` — Ubuntu package/service definitions.
- `docs/architecture.md` — protocol, threat boundaries, and delivery model.

## Delivery flow

```text
Odoo POS browser -> 127.0.0.1 agent -> SQLite outbox -> Odoo addon
```

The idempotency key is the Odoo POS order UUID. Repeating the same order is
safe; a different payload for the same UUID is rejected.

## Development checks

```bash
cd agent
go test ./...
make deb VERSION=0.1.0
```

## Installing the components

1. Copy `odoo_addons/pos_local_agent` into Odoo's addons path and install the
   **POS Local Agent** module.
2. Build and install the Ubuntu package from `agent/`.
3. Create `/etc/odoo-pos-agent/config.json` from
   `agent/config.example.json`; use a unique agent id and secret per device.
4. Provision the same secret in Odoo under
   `pos_local_agent.<agent_id>.secret`.

The browser never receives the shared secret. Do not commit real device
configuration, SQLite databases, Odoo databases, or generated `.deb` files.

Russian quick-start: [docs/installation-ru.md](docs/installation-ru.md).

## Status

This is an MVP intended for pilot testing. The existing Odoo POS offline mode
can be sufficient for normal browser reconnects; this extension is for sites
that need an independent local receipt buffer and background retry path.
