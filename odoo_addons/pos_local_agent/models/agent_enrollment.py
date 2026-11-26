from odoo import fields, models


class PosLocalAgentEnrollment(models.Model):
    _name = "pos.local.agent.enrollment"
    _description = "POS Local Agent Enrollment"
    _order = "create_date desc"

    config_id = fields.Many2one("pos.config", required=True, ondelete="cascade", index=True)
    store_number = fields.Integer(required=True, default=1)
    token_hash = fields.Char(required=True, index=True, copy=False)
    expires_at = fields.Datetime(required=True, index=True)
    used_at = fields.Datetime(readonly=True, index=True)
    agent_id = fields.Char(readonly=True, index=True)
    device_name = fields.Char(readonly=True)

    _token_hash_unique = models.Constraint(
        "UNIQUE(token_hash)",
        "Pairing token must be unique.",
    )
