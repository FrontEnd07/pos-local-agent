import hashlib
import hmac
import json
import re
import secrets

from odoo import fields, http
from odoo.http import request


class PosLocalAgentController(http.Controller):
    """Receives an idempotent, agent-stored POS order.

    Device provisioning must create the system parameter
    `pos_local_agent.<agent_id>.secret`.  The browser never receives it.
    """

    @http.route(
        "/pos_local_agent/v1/enroll",
        type="http",
        auth="public",
        methods=["POST"],
        csrf=False,
    )
    def enroll_agent(self):
        try:
            payload = json.loads(request.httprequest.get_data(cache=False))
            pairing_code = str(payload.get("pairing_code", "")).strip()
            device_name = str(payload.get("device_name", "")).strip()[:120]
        except (AttributeError, TypeError, json.JSONDecodeError):
            return request.make_json_response({"error": "Неверный формат запроса"}, status=400)
        if not re.fullmatch(r"\d{8}", pairing_code):
            return request.make_json_response({"error": "Код должен содержать 8 цифр"}, status=400)

        token_hash = hashlib.sha256(pairing_code.encode()).hexdigest()
        # Lock the matching row so the same one-time code cannot be consumed by
        # two terminals concurrently.
        request.env.cr.execute(
            """
            SELECT id
              FROM pos_local_agent_enrollment
             WHERE token_hash = %s
               AND used_at IS NULL
               AND expires_at > NOW()
             FOR UPDATE SKIP LOCKED
            """,
            [token_hash],
        )
        row = request.env.cr.fetchone()
        if not row:
            return request.make_json_response(
                {"error": "Код подключения неверен, уже использован или истёк"}, status=400
            )

        enrollment = request.env["pos.local.agent.enrollment"].sudo().browse(row[0])
        config = enrollment.config_id.exists()
        if not config:
            return request.make_json_response({"error": "Касса Odoo не найдена"}, status=404)

        agent_id = f"store-{enrollment.store_number:03d}-pos-{config.id:03d}"
        shared_secret = secrets.token_urlsafe(32)
        key = f"pos_local_agent.{agent_id}.secret"
        parameter_model = request.env["ir.config_parameter"].sudo()
        parameter = parameter_model.search([("key", "=", key)], limit=1)
        if parameter:
            parameter.value = shared_secret
        else:
            parameter_model.create({"key": key, "value": shared_secret})

        enrollment.write(
            {
                "used_at": fields.Datetime.now(),
                "agent_id": agent_id,
                "device_name": device_name,
            }
        )
        return request.make_json_response(
            {
                "ok": True,
                "store_number": enrollment.store_number,
                "pos_config_id": config.id,
                "agent_id": agent_id,
                "shared_secret": shared_secret,
                "pos_start_path": f"/pos/ui/{config.id}/login",
                "pos_name": config.name,
            }
        )

    @http.route(
        "/pos_local_agent/v1/pos-config",
        type="http",
        auth="public",
        methods=["GET"],
        csrf=False,
    )
    def resolve_pos_config(self, config_id=None, **_kwargs):
        """Validate the POS config selected by the local-agent setup wizard."""
        try:
            config_id = int(config_id or 0)
        except (TypeError, ValueError):
            config_id = 0
        config = request.env["pos.config"].sudo().browse(config_id).exists()
        if not config:
            return request.make_json_response(
                {"error": f"Касса Odoo с ID {config_id} не найдена"}, status=404
            )
        return request.make_json_response(
            {
                "ok": True,
                "pos_config_id": config.id,
                "name": config.name,
                "company_id": config.company_id.id,
            }
        )

    @http.route(
        "/pos_local_agent/v1/orders",
        type="http",
        auth="none",
        methods=["POST"],
        csrf=False,
    )
    def receive_order(self):
        raw = request.httprequest.get_data(cache=False)
        agent_id = request.httprequest.headers.get("X-POS-Agent-ID", "")
        signature = request.httprequest.headers.get("X-POS-Agent-Signature", "")
        # In Odoo 20 ``ir.config_parameter`` is a regular model without the
        # former ``get_param`` convenience method.  Read the value explicitly
        # so this endpoint also works when the agent retries after a restart.
        parameter = request.env["ir.config_parameter"].sudo().search(
            [("key", "=", f"pos_local_agent.{agent_id}.secret")], limit=1
        )
        secret = parameter.value if parameter else ""
        expected = hmac.new(
            (secret or "").encode(), raw, hashlib.sha256
        ).hexdigest()
        if not agent_id or not secret or not hmac.compare_digest(expected, signature):
            return request.make_json_response({"error": "unauthorized"}, status=401)

        try:
            payload = json.loads(raw)
            order = payload["order"]
            key = payload["idempotency_key"]
            context = payload.get("context", {})
        except (KeyError, TypeError, json.JSONDecodeError):
            return request.make_json_response({"error": "invalid payload"}, status=400)
        if not key or order.get("uuid") != key:
            return request.make_json_response({"error": "invalid idempotency key"}, status=400)

        # The regular POS request may already have reached Odoo (the initial
        # rollout uses a deliberate dual-write).  Acknowledge that exact UUID
        # without processing it a second time.
        existing_order = request.env["pos.order"].sudo().search(
            [("uuid", "=", key)], limit=1
        )
        if existing_order:
            return request.make_json_response({"idempotency_key": key, "accepted": True})

        # An auth="none" route has no active company in its request context.
        # POS serialisation includes the company's numeric id, so establish it
        # explicitly before Odoo computes taxes and prices for an offline sale.
        company_id = order.get("company_id")
        if not isinstance(company_id, int) or not company_id:
            return request.make_json_response({"error": "invalid company"}, status=400)
        context = dict(context)
        context["allowed_company_ids"] = [company_id]
        order_model = request.env["pos.order"].sudo().with_context(**context)

        # ``sync_from_ui`` ends by serialising a full response intended for a
        # logged-in browser.  This authenticated-agent route has no browser
        # user, so that response triggers mail notification computations with
        # an empty partner.  Persist the new order using the same internal POS
        # creation method, then return the compact acknowledgement the agent
        # actually needs.
        order_id = order_model._process_order(order, False)
        created_order = order_model.browse(order_id)
        created_order._ensure_access_token()
        if not request.env.context.get("preparation"):
            created_order.config_id.notify_synchronisation(
                created_order.config_id.current_session_id.id,
                context.get("device_identifier", 0),
            )
        return request.make_json_response({"idempotency_key": key, "accepted": True})
