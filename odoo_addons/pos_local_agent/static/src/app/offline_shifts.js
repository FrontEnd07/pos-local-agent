import { Component, proxy, useProps, t, onWillUnmount } from '@odoo/owl';
import { Dialog } from '@web/core/dialog/dialog';
import { AlertDialog } from '@web/core/confirmation_dialog/confirmation_dialog';
import { patch } from '@web/core/utils/patch';
import { PosStore } from '@point_of_sale/app/services/pos_store';
import { OpeningControlPopup } from '@point_of_sale/app/components/popups/opening_control_popup/opening_control_popup';
import { PaymentScreen } from '@point_of_sale/app/screens/payment_screen/payment_screen';

const URL = 'http://127.0.0.1:17861';
const key = (pos) => `agent.shift.${pos.config.id}`;
export function usesAgent(pos){
    const params=new URLSearchParams(location.search);
    if(params.has('local_agent_off'))return false;
    // A saved shift is recovery data, not permission to enable agent mode.
    // Direct server sessions use normal Odoo synchronization by default.
    return location.port==='17861'||params.get('local_agent')==='1';
}
async function checkRegisterBinding(pos){
    const health=await agentRequest('/healthz');
    const match=health.pos_start_path?.match(/\/pos\/ui\/(\d+)/);
    if(!match || Number(match[1])!==pos.config.id){
        throw new Error(`Локальный агент подключён к кассе ID ${match?.[1] || 'неизвестно'}, а открыт POS ID ${pos.config.id}. Подключите эту кассу через настройку её собственного агента.`);
    }
}
export async function agentRequest(path, body) {
    const response = await fetch(URL + path, {method: body ? 'POST' : 'GET', headers: {'Content-Type':'application/json'}, body: body && JSON.stringify(body), signal: AbortSignal.timeout(8000)});
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || 'Агент недоступен');
    return data;
}
export async function cashOnlyOffline(pos, method){
    if(!usesAgent(pos))return true;
    if(method.type==='cash') return true;
    let online=false;
    try{online=(await agentRequest('/v1/connectivity')).online;}catch{}
    if(!online){pos.dialog.add(AlertDialog,{title:'Оплата картой недоступна',body:'Нет связи с сервером. Принимайте оплату наличными.'});return false;}
    return true;
}
patch(PaymentScreen.prototype,{
    async addNewPaymentLine(method){
        if(!(await cashOnlyOffline(this.pos,method)))return false;
        return super.addNewPaymentLine(...arguments);
    },
});
export async function shiftOperation(pos, kind, payload, id = crypto.randomUUID()) {
    await checkRegisterBinding(pos);
    const shift = JSON.parse(localStorage.getItem(key(pos)) || 'null');
    if (!shift?.open) throw new Error('Сначала откройте локальную смену');
    return agentRequest('/v1/operations', {event_uuid:id, shift_uuid:shift.uuid, kind, payload});
}
async function openShift(pos, amount, notes) {
    await checkRegisterBinding(pos);
    const current = await agentRequest('/v1/shifts/current');
    let shift = JSON.parse(localStorage.getItem(key(pos)) || 'null');
    if (current.shift_uuid) {
        shift = {uuid:current.shift_uuid, open:true};
    } else {
        shift = {uuid:crypto.randomUUID(),open:true};
        await agentRequest('/v1/operations', {event_uuid:shift.uuid,shift_uuid:shift.uuid,kind:'open',payload:{config_id:pos.config.id,session_id:pos.session.id,amount,notes}});
    }
    localStorage.setItem(key(pos),JSON.stringify(shift));
    pos.session.state='opened';
}

class ShiftDialog extends Component {
    static template='pos_local_agent.ShiftDialog';
    static components={Dialog};
    props=useProps({pos:t.object(),close:t.function(),opening:t.boolean(),cash:t.boolean().optional(false)});
    setup(){
        this.eventID=crypto.randomUUID();this.opened=false;
        this.state=proxy({amount:'0',notes:'',busy:false,error:'',direction:'in'});
        onWillUnmount(()=>{
            if(this.props.opening&&!this.opened){
                const pos=this.props.pos;
                pos.resetCashier();pos.accessRight.hasLoggedIn.set(false);pos.login=true;pos.navigate('LoginScreen');
            }
        });
    }
    updateField(field,event){this.state[field]=event.target.value;}
    async confirm(){
        if(this.state.busy)return;
        const amount=Number(this.state.amount.replace(',','.'));
        if(!Number.isFinite(amount)||amount<0){this.state.error='Укажите корректную сумму';return;}
        this.state.busy=true;
        try{
            const pos=this.props.pos;
            if(this.props.cash){await shiftOperation(pos,'cash',{type:this.state.direction,amount,reason:this.state.notes,partner_id:pos.getCashier()?.work_contact_id?.id || false},this.eventID);}
            else if(this.props.opening){await openShift(pos,amount,this.state.notes);this.opened=true;}
            else{
                const cash=pos.config.payment_method_ids.find(p=>p.type==='cash');
                await shiftOperation(pos,'close',{payments:cash?{[cash.id]:amount}:{},notes:this.state.notes},this.eventID);
                const shift=JSON.parse(localStorage.getItem(key(pos)));shift.open=false;
                localStorage.setItem(key(pos),JSON.stringify(shift));
                pos.resetCashier();
                pos.accessRight.hasLoggedIn.set(false);
                pos.login=true;
                pos.navigate('LoginScreen');
                pos.notification.add('Смена закрыта на кассе. Данные передаются на сервер автоматически.',{type:'success'});
            }
            this.props.close();
        }catch(e){this.state.error=e.message;}finally{this.state.busy=false;}
    }
}

patch(PosStore.prototype,{
    async processServerData(){
        await super.processServerData(...arguments);
        this.recoverAgentSessionReference();
    },
    recoverAgentSessionReference(){
        if(this.session)return;
        const sessions=this.models['pos.session'].filter(session=>
            session.config_id?.id===this.config.id && session.state!=='closed');
        if(sessions.length===1){
            // Cached /pos/ui HTML can still contain the previous session ID,
            // while load_data already returned the replacement session.
            odoo.pos_session_id=sessions[0].id;
        }
    },
    closeOtherTabs(){
        this.recoverAgentSessionReference();
        if(!this.session){
            throw new Error('Не удалось загрузить текущую смену кассы. Подключите LAN и повторно откройте кассу через её стартовый адрес. Локальные чеки сохранены.');
        }
        return super.closeOtherTabs(...arguments);
    },
    async setup(){
        await super.setup(...arguments);
        this.retailAgentSync=proxy({active:usesAgent(this),pending:null,error:false});
        const poll=async()=>{
            this.retailAgentSync.active=usesAgent(this);
            if(!this.retailAgentSync.active)return;
            try{
                await checkRegisterBinding(this);
                const queue=await agentRequest('/v1/queue');
                this.retailAgentSync.pending=queue.pending_receipts??null;
                this.retailAgentSync.error=false;
                const pending=this.getPendingOrder();
                const paid=[...pending.orderToCreate,...pending.orderToUpdate].filter(o=>o.finalized);
                if(paid.length&&!this.data.network.offline){
                    const rows=await this.data.call('pos.order','search_read',[[['uuid','in',paid.map(o=>o.uuid)],['state','in',['paid','done','invoiced']]],['uuid']]);
                    const confirmed=new Set(rows.map(r=>r.uuid));
                    for(const order of paid){if(confirmed.has(order.uuid))this.removePendingOrder(order);}
                }
            }catch{this.retailAgentSync.error=true;}
        };
        poll();this.retailAgentSyncTimer=setInterval(poll,5000);
    },
    async syncAllOrders(){
        if(usesAgent(this)) return [];
        return super.syncAllOrders(...arguments);
    },
    async cashMove(){
        if(!usesAgent(this))return super.cashMove(...arguments);
        if(!(await ensureShift(this)))return;
        this.dialog.add(ShiftDialog,{pos:this,opening:false,cash:true});
    },
    async closeSession(){
        if(this.retailShiftClosed){this.dialog.add(ShiftDialog,{pos:this,opening:true});return;}
        if(!usesAgent(this))return super.closeSession(...arguments);
        const savedShift=JSON.parse(localStorage.getItem(key(this))||'null');
        if(savedShift&&!savedShift.open){
            this.dialog.add(AlertDialog,{title:'Смена уже закрыта',body:'Для следующей продажи сначала откройте новую смену.'});
            return;
        }
        const drafts=this.models['pos.order'].filter(o=>!o.finalized&&o.lines.length);
        if(drafts.length){this.dialog.add(AlertDialog,{title:'Есть незавершённые заказы',body:'Завершите или удалите открытые заказы перед закрытием смены.'});return;}
        if(!JSON.parse(localStorage.getItem(key(this))||'null')?.open){
            await openShift(this,0,'Подключение текущей смены');
        }
        this.dialog.add(ShiftDialog,{pos:this,opening:false});
    },
    requestAgentOpeningAfterLogin(){
        if(this.retailShiftClosed){this.dialog.add(ShiftDialog,{pos:this,opening:true});}
    },
    get retailShiftClosed(){
        const shift=JSON.parse(localStorage.getItem(key(this))||'null');
        return usesAgent(this)&&Boolean(shift&&!shift.open);
    },
});
patch(OpeningControlPopup.prototype,{
    async confirm(){
        if(!usesAgent(this.pos))return super.confirm(...arguments);
        try{await openShift(this.pos,this.pos.parseCurrency(this.state.openingCash),this.state.notes);this.props.close();}
        catch(e){this.dialog.add(AlertDialog,{title:'Не удалось открыть смену',body:e.message});}
    },
});
export async function ensureShift(pos){
    await checkRegisterBinding(pos);
    const shift=JSON.parse(localStorage.getItem(key(pos))||'null');
    if(shift&&!shift.open){pos.dialog.add(ShiftDialog,{pos,opening:true});return false;}
    if(!shift) await openShift(pos,0,'Подключение текущей смены');
    return true;
}
