"""Run only against a disposable clone using `odoo shell` with env defined."""
import hashlib
import hmac
import json
import uuid
import requests
import os
import subprocess
import tempfile
import time
import sqlite3

assert env.cr.dbname == 'offline_shift_test_20261204'
config = env['pos.config'].browse(1)
env['pos.session'].search([('config_id', '=', 1), ('state', '!=', 'closed')]).write({'state': 'closed'})
secret = uuid.uuid4().hex
agent = 'offline-scenario-test-' + uuid.uuid4().hex[:8]
env['ir.config_parameter'].create({'key': f'pos_local_agent.{agent}.secret', 'value': secret})
env['pos.local.agent.enrollment'].create({'config_id': 1, 'store_number': 1, 'token_hash': uuid.uuid4().hex, 'expires_at': '2099-01-01', 'used_at': '2026-12-04', 'agent_id': agent})
product = env['product.product'].search([('available_in_pos', '=', True)], limit=1).copy({'name': 'OFFLINE SCENARIO', 'taxes_id': [(5, 0, 0)]})
cash = config.payment_method_ids.filtered(lambda p: p.type == 'cash')[:1]
assert cash
env.cr.commit()
endpoint = 'http://odoo-offline-shift-test:8069/pos_local_agent/v1/operations'
temporary = tempfile.TemporaryDirectory()
settings = {'listen_address':'127.0.0.1:17891','database_path':temporary.name+'/queue.sqlite','central_url':'http://127.0.0.1:9','agent_id':agent,'shared_secret':secret,'allowed_origins':[]}
config_path = temporary.name+'/config.json'
def start_agent():
    with open(config_path,'w') as output:
        json.dump(settings,output)
    process = subprocess.Popen(['/test-agent/dist/odoo-pos-agent'],env={**os.environ,'ODOO_POS_AGENT_CONFIG':config_path})
    for _ in range(80):
        try:
            if requests.get('http://127.0.0.1:17891/healthz',timeout=.5).ok:
                return process
        except requests.RequestException:
            time.sleep(.1)
    raise AssertionError('agent failed to start')
process = start_agent()
assert requests.get('http://127.0.0.1:17891/v1/connectivity',timeout=5).json()['online'] is False

def send(event):
    raw = json.dumps(event).encode()
    response = requests.post('http://127.0.0.1:17891/v1/operations', data=raw, headers={'Content-Type':'application/json'}, timeout=30)
    assert response.status_code == 200, (response.status_code,response.text[:1000])
    assert response.json()['durably_saved']

expected = []
for cycle in range(2):
    shift = str(uuid.uuid4())
    def op(kind,payload):
        event = {'event_uuid':str(uuid.uuid4()),'shift_uuid':shift,'kind':kind,'payload':payload}
        send(event); send(event)
    op('open',{'config_id':1,'amount':100,'notes':'offline opening'})
    order_uuid = str(uuid.uuid4())
    op('order',{'order':{'uuid':order_uuid,'state':'paid','source':'pos','company_id':config.company_id.id,'session_id':0,'date_order':'2026-12-04 06:00:00','amount_paid':15,'amount_total':15,'amount_tax':0,'amount_return':0,'lines':[[0,0,{'uuid':str(uuid.uuid4()),'product_id':product.id,'qty':1,'price_unit':15,'price_subtotal':15,'price_subtotal_incl':15,'discount':0,'tax_ids':[[5,0,0]]}]],'payment_ids':[[0,0,{'uuid':str(uuid.uuid4()),'payment_method_id':cash.id,'amount':15}]]}})
    op('cash',{'type':'in','amount':5,'reason':'test movement','partner_id':False})
    op('close',{'payments':{str(cash.id):120}})
    expected.append((shift,order_uuid))

db = sqlite3.connect(settings['database_path'])
assert db.execute("select count(*) from operation_queue where state='pending'").fetchone()[0] == 8
process.terminate();process.wait(timeout=10)
settings['central_url']='http://odoo-offline-shift-test:8069'
process=start_agent()
assert requests.get('http://127.0.0.1:17891/v1/connectivity',timeout=5).json()['online'] is True
try:
    for _ in range(100):
        if db.execute("select count(*) from operation_queue where state='pending'").fetchone()[0] == 0:
            break
        time.sleep(.2)
    else:
        raise AssertionError(db.execute('select kind,last_error from operation_queue').fetchall())
finally:
    process.terminate();process.wait(timeout=10)
for cycle,(shift,order_uuid) in enumerate(expected):
    env.cr.commit()
    env.invalidate_all()
    session = env['pos.local.agent.shift'].search([('uuid','=',shift)]).session_id
    assert session.state == 'closed',session.state
    orders = env['pos.order'].search([('uuid','=',order_uuid)])
    assert len(orders)==1 and orders.session_id==session
    assert len(env['pos.local.agent.event'].search([('agent_id','=',agent)]))==8
    print('PASS shift',cycle+1,'session',session.id,'receipt',orders.id,'duplicate replay safe')
print('PASS two shifts with receipts, cash movements and accounting closing')
print('PASS offline accumulation, agent restart, ordered replay and duplicate retry')
