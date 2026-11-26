import { AlertDialog } from "@web/core/confirmation_dialog/confirmation_dialog";
import { _t } from "@web/core/l10n/translation";
import { patch } from "@web/core/utils/patch";
import OrderPaymentValidation from "@point_of_sale/app/utils/order_payment_validation";

const AGENT_URL = "http://127.0.0.1:17861";
const AGENT_TIMEOUT_MS = 8000;
// Retrying validation must resend the exact same bytes. Odoo can update
// transient order fields between attempts, while the agent deliberately
// rejects a changed payload for an already used idempotency key.
const agentPayloadByOrderUuid = new Map();
// A reversible diagnostic switch.  It lets us compare Odoo's stock offline
// queue with the agent-backed flow without uninstalling the module.
const LOCAL_AGENT_DISABLED = new URLSearchParams(window.location.search).has(
    "local_agent_off"
);

async function persistPaidOrderInAgent(validation) {
    const { order, pos } = validation;
    // Do not mutate the in-memory draft order before the agent has committed it.
    if (!agentPayloadByOrderUuid.has(order.uuid)) {
        const serializedOrder = order.serializeForORM({ keepCommands: true });
        serializedOrder.state = "paid";
        serializedOrder.source = "pos";
        agentPayloadByOrderUuid.set(
            order.uuid,
            JSON.stringify({
                idempotency_key: order.uuid,
                order: serializedOrder,
                context: pos.getSyncAllOrdersContext([order]),
            })
        );
    }

    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), AGENT_TIMEOUT_MS);
    try {
        const response = await fetch(`${AGENT_URL}/v1/orders`, {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            signal: controller.signal,
            body: agentPayloadByOrderUuid.get(order.uuid),
        });
        const payload = await response.json().catch(() => ({}));
        if (!response.ok || !payload.durably_saved || payload.idempotency_key !== order.uuid) {
            throw new Error(payload.error || `HTTP ${response.status}`);
        }
        return true;
    } catch (error) {
        const isTimeout = error?.name === "AbortError";
        const isUnavailable = error instanceof TypeError;
        const isPayloadConflict = error?.message?.includes("idempotency key has different payload");
        const details = isTimeout
            ? _t("Локальный агент кассы не ответил за 8 секунд.")
            : isUnavailable
              ? _t("Локальный агент кассы не запущен или недоступен на порту 17861.")
              : isPayloadConflict
                ? _t("Этот чек уже был сохранён ранее, но его данные изменились между попытками оплаты.")
              : _t("Агент вернул ошибку: %s", error?.message || _t("неизвестная ошибка"));
        pos.dialog.add(AlertDialog, {
            title: _t("Не удалось сохранить чек на кассе"),
            body: _t(
                "Продажа не завершена, потому что локальное хранилище не подтвердило надёжное сохранение чека. %s Проверьте POS-агент и повторите оплату.",
                details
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
        // Keep the immutable snapshot for the lifetime of the POS page. Odoo
        // can invoke validation again after the receipt screen is already
        // shown; that retry must still send byte-for-byte identical data.
        return await super.finalizeValidation();
    },
});
