package qhatu

import (
	"errors"
	"net/http"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
)

// POST /api/qhatu/payments/{group}/simulate {approve} — botones Aprobar/Rechazar del
// simulador de Yape/Plin. Solo el dueño del checkout. ms-payments-qr decide y avisa
// al core por el webhook antes de responder.
func handlePaymentSimulate(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	var body struct {
		Approve bool `json:"approve"`
	}
	if err := e.BindBody(&body); err != nil {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "Datos inválidos.", nil)
	}
	orders, err := groupOrders(e.App, e.Request.PathValue("group"))
	if err != nil || len(orders) == 0 || orders[0].GetString("customer_id") != user.Id {
		return apiErr(e, http.StatusNotFound, "not_found", "Pago no encontrado.", nil)
	}
	paymentID := orders[0].GetString("payment_ref")
	if paymentID == "" || orders[0].GetString("payment_method") != "digital_wallet" {
		return apiErr(e, http.StatusConflict, "no_payment", "Este pedido no tiene un cobro pendiente.", nil)
	}

	err = msclient.Post(e.Request.Context(), paymentsURL(), "/payments/"+paymentID+"/simulate",
		map[string]any{"approve": body.Approve}, nil)
	var me *msclient.Error
	if errors.As(err, &me) && me.Status == http.StatusConflict {
		return apiErr(e, http.StatusConflict, "already_decided", "Este pago ya fue procesado.", nil)
	}
	if errors.As(err, &me) && me.Status == http.StatusNotFound {
		return apiErr(e, http.StatusGone, "payment_expired",
			"La pasarela simulada ya no tiene este cobro (¿se reinició?). Vuelve a hacer el pedido.", nil)
	}
	if err != nil {
		e.App.Logger().Error("simulación de pago falló", "error", err)
		return apiErr(e, http.StatusBadGateway, "payment_unavailable", "La pasarela de pago no responde.", nil)
	}

	orders, _ = groupOrders(e.App, e.Request.PathValue("group"))
	out := make([]map[string]any, 0, len(orders))
	for _, o := range orders {
		out = append(out, map[string]any{
			"id": o.Id, "status": o.GetString("status"), "payment_status": o.GetString("payment_status"),
		})
	}
	return e.JSON(http.StatusOK, map[string]any{"orders": out})
}

// POST /api/qhatu/internal/payments — webhook de ms-payments-qr (X-Internal-Secret).
// Idempotente: solo toca órdenes que siguen en "created".
func handlePaymentWebhook(e *core.RequestEvent) error {
	if !internalOK(e) {
		return apiErr(e, http.StatusUnauthorized, "unauthorized", "unauthorized", nil)
	}
	var body struct {
		PaymentID string `json:"payment_id"`
		Reference string `json:"reference"`
		Status    string `json:"status"`
	}
	if err := e.BindBody(&body); err != nil || body.PaymentID == "" {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "invalid body", nil)
	}
	if body.Status != "approved" && body.Status != "rejected" {
		return apiErr(e, http.StatusBadRequest, "invalid_status", "invalid status", nil)
	}

	updated := 0
	err := e.App.RunInTransaction(func(tx core.App) error {
		orders, err := tx.FindRecordsByFilter("orders",
			"checkout_group_id = {:g} && payment_ref = {:p} && status = 'created'", "", 0, 0,
			map[string]any{"g": body.Reference, "p": body.PaymentID})
		if err != nil {
			return err
		}
		for _, o := range orders {
			if body.Status == "approved" {
				o.Set("status", "preparing_in_stalls")
				o.Set("payment_status", "paid")
				if err := tx.Save(o); err != nil {
					return err
				}
				if err := issueQR(tx, o); err != nil {
					return err
				}
			} else {
				o.Set("status", "cancelled")
				if err := tx.Save(o); err != nil {
					return err
				}
				if err := closeSubOrders(tx, o.Id); err != nil {
					return err
				}
			}
			updated++
		}
		return nil
	})
	if err != nil {
		return err
	}
	e.App.Logger().Info("webhook de pago", "payment", body.PaymentID, "status", body.Status, "orders", updated)
	return e.JSON(http.StatusOK, map[string]any{"updated": updated})
}
