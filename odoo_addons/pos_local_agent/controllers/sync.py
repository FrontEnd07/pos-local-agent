import hashlib
import hmac
import json

from odoo import http
from odoo.http import request


class PosLocalAgentController(http.Controller):
    """Receives an idempotent, agent-stored POS order.

    Device provisioning must create the system parameter
    `pos_local_agent.<agent_id>.secret`.  The browser never receives it.
    """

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
