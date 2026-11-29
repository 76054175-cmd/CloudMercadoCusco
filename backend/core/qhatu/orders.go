package qhatu

import (
	"net/http"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/core/settings"
	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/qrtoken"
)

func ownOrder(e *core.RequestEvent, user *core.Record) (*core.Record, error) {
	o, err := e.App.FindRecordById("orders", e.Request.PathValue("id"))
	if err != nil || o.GetString("customer_id") != user.Id {
		return nil, apiErr(e, http.StatusNotFound, "not_found", "Pedido no encontrado.", nil)
	}
	return o, nil
}

// GET /api/qhatu/orders/{id}/qr — token del QR de recojo (solo el cliente dueño).
func handleOrderQR(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	o, err := ownOrder(e, user)
	if o == nil {
		return err
	}
	hash := o.GetString("qr_token_hash")
	if hash == "" || inList(o.GetString("status"), []string{"cancelled", "no_show"}) {
		return apiErr(e, http.StatusConflict, "qr_unavailable", "Este pedido no tiene QR activo.", nil)
	}
	token, err := qrToken(o)
	if err != nil {
		return err
	}
	if qrtoken.Hash(token) != hash {
		// El secreto cambió después de emitir el QR.
		return apiErr(e, http.StatusConflict, "qr_invalid", "El QR de este pedido ya no es válido. Comunícate con el mercado.", nil)
	}
	exp := o.GetDateTime("created").Time().Add(QRValidity)
	return e.JSON(http.StatusOK, map[string]any{"token": token, "expires_at": exp.UTC().Format(time.RFC3339)})
}

// POST /api/qhatu/orders/{id}/cancel — solo si todas las sub-órdenes siguen en
// pending_vendor (§4.4). Reembolso completo; penalización si es tardía (§4.5).
func handleOrderCancel(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	o, err := ownOrder(e, user)
	if o == nil {
		return err
	}
	status := o.GetString("status")
	if status != "created" && status != "preparing_in_stalls" {
		return apiErr(e, http.StatusConflict, "not_cancellable", "Este pedido ya no se puede cancelar.", nil)
	}
	busy, err := e.App.FindRecordsByFilter("sub_orders", "order_id = {:o} && status != 'pending_vendor'", "", 1, 0,
		map[string]any{"o": o.Id})
	if err != nil {
		return err
	}
	if len(busy) > 0 {
		return apiErr(e, http.StatusConflict, "not_cancellable",
			"Algún puesto ya empezó a preparar tu pedido; ya no se puede cancelar.", nil)
	}

	paid := o.GetString("payment_status") == "paid"
	amount := o.GetFloat("total_amount")
	refundRef := ""
	if paid {
		var res struct {
			RefundID string `json:"refund_id"`
		}
		if err := msclient.Post(e.Request.Context(), paymentsURL(), "/refunds", map[string]any{
			"payment_id": o.GetString("payment_ref"), "amount": amount, "reason": "customer_cancelled",
		}, &res); err != nil {
			e.App.Logger().Error("reembolso falló", "error", err, "order", o.Id)
			return apiErr(e, http.StatusBadGateway, "refund_unavailable", "No pudimos procesar el reembolso. Intenta en un momento.", nil)
		}
		refundRef = res.RefundID
	}

	late := status == "preparing_in_stalls" &&
		time.Since(o.GetDateTime("created").Time()) > time.Duration(setInt(e.App, "trust_late_cancel_after_min", 10))*time.Minute

	err = e.App.RunInTransaction(func(tx core.App) error {
		o, err := tx.FindRecordById("orders", o.Id)
		if err != nil {
			return err
		}
		o.Set("status", "cancelled")
		if paid {
			o.Set("payment_status", "refunded")
			o.Set("refund_amount", amount)
		}
		if err := tx.Save(o); err != nil {
			return err
		}
		if err := closeSubOrders(tx, o.Id); err != nil {
			return err
		}
		// Pago en mercado: no hubo cobro; se registra igual para auditoría.
		if paid || o.GetString("payment_method") == "pay_at_market" {
			col, err := tx.FindCollectionByNameOrId("refunds")
			if err != nil {
				return err
			}
			r := core.NewRecord(col)
			r.Set("order_id", o.Id)
			r.Set("amount", amount)
			r.Set("reason", "customer_cancelled")
			if paid {
				r.Set("status", "processed")
				r.Set("provider_ref", refundRef)
			} else {
				r.Set("status", "not_applicable")
			}
			if err := tx.Save(r); err != nil {
				return err
			}
		}
		if late {
			return AdjustTrust(tx, user.Id, o.Id, "late_cancel", settings.Float(tx, "trust_late_cancel_delta", -5))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"status": "cancelled", "refunded": paid, "late_cancel": late})
}

// AdjustTrust aplica delta al trust_score (0..trust_max), registra trust_events y
// bloquea la cuenta si baja de trust_block_below (§4.5).
func AdjustTrust(tx core.App, userID, orderID, event string, delta float64) error {
	u, err := tx.FindRecordById("users", userID)
	if err != nil {
		return err
	}
	maxScore := settings.Float(tx, "trust_max", 150)
	score := u.GetFloat("trust_score") + delta
	score = min(max(score, 0), maxScore)
	u.Set("trust_score", score)
	if score < settings.Float(tx, "trust_block_below", 40) {
		u.Set("is_blocked", true)
	}
	if err := tx.Save(u); err != nil {
		return err
	}
	col, err := tx.FindCollectionByNameOrId("trust_events")
	if err != nil {
		return err
	}
	ev := core.NewRecord(col)
	ev.Set("user_id", userID)
	ev.Set("order_id", orderID)
	ev.Set("event", event)
	ev.Set("delta", delta)
	ev.Set("score_after", score)
	return tx.Save(ev)
}
