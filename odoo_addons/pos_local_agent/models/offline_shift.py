from odoo import fields, models


class OfflineShift(models.Model):
    _name = 'pos.local.agent.shift'
    _description = 'Local register shift'

    uuid = fields.Char(required=True)
    agent_id = fields.Char(required=True)
    session_id = fields.Many2one('pos.session', required=True)
    _uuid_unique = models.Constraint('UNIQUE(uuid)', 'Shift UUID must be unique.')


class OfflineEvent(models.Model):
    _name = 'pos.local.agent.event'
    _description = 'Acknowledged register operation'

    uuid = fields.Char(required=True)
    agent_id = fields.Char(required=True)
    digest = fields.Char(required=True)
    _uuid_unique = models.Constraint('UNIQUE(uuid)', 'Event UUID must be unique.')
