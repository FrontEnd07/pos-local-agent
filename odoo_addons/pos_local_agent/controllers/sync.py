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

    @http.route('/pos_local_agent/v1/operations', type='http', auth='none', methods=['POST'], csrf=False)
    def receive_operation(self):
        raw = request.httprequest.get_data(cache=False)
        agent = request.httprequest.headers.get('X-POS-Agent-ID', '')
        parameter = request.env['ir.config_parameter'].sudo().search([
            ('key', '=', f'pos_local_agent.{agent}.secret')], limit=1)
        signature = request.httprequest.headers.get('X-POS-Agent-Signature', '')
        if not parameter or not hmac.compare_digest(hmac.new(parameter.value.encode(), raw, hashlib.sha256).hexdigest(), signature):
            return request.make_json_response({'error': 'unauthorized'}, status=401)
        event = json.loads(raw)
        request.update_env(user=1)
        key, shift_uuid, kind, data = event['event_uuid'], event['shift_uuid'], event['kind'], event['payload']
        # Serialize all operations from one terminal, including duplicate retries.
        request.env.cr.execute('SELECT pg_advisory_xact_lock(hashtext(%s))', [agent])
        digest = hashlib.sha256(raw).hexdigest()
        events = request.env['pos.local.agent.event'].sudo()
        previous = events.search([('uuid', '=', key)], limit=1)
        if previous:
            if previous.agent_id != agent or previous.digest != digest:
                return request.make_json_response({'error': 'event payload conflict'}, status=409)
            return request.make_json_response({'idempotency_key': key, 'accepted': True})
        shifts = request.env['pos.local.agent.shift'].sudo()
        shift = shifts.search([('uuid', '=', shift_uuid)], limit=1)
        if kind == 'open':
            config = request.env['pos.config'].sudo().browse(int(data['config_id'])).exists()
            enrollment = request.env['pos.local.agent.enrollment'].sudo().search([
                ('agent_id', '=', agent), ('config_id', '=', config.id), ('used_at', '!=', False)], limit=1)
            if not enrollment:
                return request.make_json_response({'error': 'device is not enrolled for this register'}, status=403)
            if shift:
                return request.make_json_response({'error': 'shift already exists'}, status=409)
            session = config.current_session_id
            if session and session.state != 'closed':
                if session.id != data.get('session_id'):
                    return request.make_json_response({'error': 'another session is active'}, status=409)
            else:
                session = request.env['pos.session'].sudo().with_company(config.company_id).create({'config_id': config.id})
            session.with_company(config.company_id).set_opening_control(float(data.get('amount', 0)), data.get('notes', ''))
            shifts.create({'uuid': shift_uuid, 'agent_id': agent, 'session_id': session.id})
        else:
            if not shift or shift.agent_id != agent:
                return request.make_json_response({'error': 'unknown shift'}, status=409)
            session = shift.session_id.with_company(shift.session_id.company_id)
            if session.state != 'opened':
                return request.make_json_response({'error': 'session is not opened'}, status=409)
            if kind == 'order':
                order = dict(data['order'])
                order['session_id'] = session.id
                model = request.env['pos.order'].sudo().with_company(session.company_id).with_context(allowed_company_ids=[session.company_id.id])
                existing = model.search([('uuid', '=', order['uuid'])], limit=1)
                if existing and existing.state != 'draft' and existing.session_id != session:
                    return request.make_json_response({'error': 'receipt belongs to another shift'}, status=409)
                if not existing or existing.state == 'draft':
                    if existing:
                        existing.session_id = session
                    if order.get('amount_total') is False:
                        # Recover snapshots from the initial offline client which
                        # serialized before setOrderPrices(). Keep the stored
                        # receipt immutable; calculate with Odoo's pricing engine.
                        order['state'] = 'draft'
                        staged = model.browse(model._process_order(order, existing))
                        for line in staged.lines:
                            line.write(line._compute_amount_line_all())
                        staged._compute_prices()
                        change = max(0, staged.currency_id.round(staged.amount_paid - staged.amount_total)) if staged.amount_total >= 0 else 0
                        model._process_payment_lines({'amount_return': -change}, staged, session, False)
                        staged._process_saved_order(False)
                    else:
                        model._process_order(order, existing)
            elif kind == 'cash':
                session.try_cash_in_out(data['type'], float(data['amount']), data['reason'], data.get('partner_id'))
            elif kind == 'close':
                session.closing_notes = data.get('notes', '')
                result = session.close_session_from_ui({int(k): float(v) for k, v in data.get('payments', {}).items()})
                if not result.get('status'):
                    raise ValueError(result.get('message', 'Session closing failed'))
            else:
                return request.make_json_response({'error': 'unknown operation'}, status=400)
        events.create({'uuid': key, 'agent_id': agent, 'digest': digest})
        return request.make_json_response({'idempotency_key': key, 'accepted': True})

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
