import hashlib
import secrets
from datetime import timedelta

from odoo import fields, models


class PosLocalAgentEnrollmentWizard(models.TransientModel):
    _name = "pos.local.agent.enrollment.wizard"
    _description = "Connect POS Local Agent"

    config_id = fields.Many2one("pos.config", required=True)
    store_number = fields.Integer(required=True, default=1)
    pairing_code = fields.Char(readonly=True)
    expires_at = fields.Datetime(readonly=True)

    def action_generate_code(self):
        self.ensure_one()
        code = f"{secrets.randbelow(100_000_000):08d}"
        expires_at = fields.Datetime.now() + timedelta(minutes=10)
        self.env["pos.local.agent.enrollment"].sudo().create(
            {
                "config_id": self.config_id.id,
                "store_number": self.store_number,
                "token_hash": hashlib.sha256(code.encode()).hexdigest(),
                "expires_at": expires_at,
            }
        )
        self.write({"pairing_code": code, "expires_at": expires_at})
        return {
            "type": "ir.actions.act_window",
            "name": "Код подключения кассы",
            "res_model": self._name,
            "res_id": self.id,
            "view_mode": "form",
            "target": "new",
        }
