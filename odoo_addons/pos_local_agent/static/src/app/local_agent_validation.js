import { AlertDialog } from "@web/core/confirmation_dialog/confirmation_dialog";
import { _t } from "@web/core/l10n/translation";
import { patch } from "@web/core/utils/patch";
import OrderPaymentValidation from "@point_of_sale/app/utils/order_payment_validation";

const AGENT_URL = "http://127.0.0.1:17861";
const AGENT_TIMEOUT_MS = 8000;
// A reversible diagnostic switch.  It lets us compare Odoo's stock offline
// queue with the agent-backed flow without uninstalling the module.
const LOCAL_AGENT_DISABLED = new URLSearchParams(window.location.search).has(
    "local_agent_off"
);

async function persistPaidOrderInAgent(validation) {
    const { order, pos } = validation;
    // Do not mutate the in-memory draft order before the agent has committed it.
    const serializedOrder = order.serializeForORM({ keepCommands: true });
    serializedOrder.state = "paid";
    serializedOrder.source = "pos";

    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), AGENT_TIMEOUT_MS);
    try {
        const response = await fetch(`${AGENT_URL}/v1/orders`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            signal: controller.signal,
            body: JSON.stringify({
                idempotency_key: order.uuid,
                order: serializedOrder,
                context: pos.getSyncAllOrdersContext([order]),
            }),
        });
        const payload = await response.json().catch(() => ({}));
        if (!response.ok || !payload.durably_saved || payload.idempotency_key !== order.uuid) {
            throw new Error(payload.error || `HTTP ${response.status}`);
        }
        return true;
    } catch (error) {
        pos.dialog.add(AlertDialog, {
            title: _t("Local receipt storage unavailable"),
            body: _t(
                "The sale was not completed because the local POS agent did not confirm durable storage. Check the local agent and try again."
            ),
        });
        console.error("POS local agent did not persist order", error);
        return false;
    } finally {
        clearTimeout(timeout);
    }
}

patch(OrderPaymentValidation.prototype, {
    async finalizeValidation() {
        if (LOCAL_AGENT_DISABLED) {
            return await super.finalizeValidation();
        }
        if (!(await persistPaidOrderInAgent(this))) {
            return false;
        }
        return await super.finalizeValidation();
    },
});
