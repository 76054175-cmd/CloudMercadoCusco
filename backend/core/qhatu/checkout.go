package qhatu

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/security"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/qrtoken"
)

// POST /api/qhatu/checkout/preview — valida el carrito y devuelve montos y elegibilidad.
func handlePreview(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	var req checkoutReq
	if err := e.BindBody(&req); err != nil {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "Datos inválidos.", nil)
	}
	return e.JSON(http.StatusOK, buildQuote(e.Request.Context(), e.App, user, req, deviceHash(e)))
}

type createdOrder struct {
	ID         string  `json:"id"`
	ShortID    string  `json:"customer_short_id"`
	MarketID   string  `json:"market_id"`
	MarketName string  `json:"market_name"`
	Total      float64 `json:"total_amount"`
	Status     string  `json:"status"`
}

// POST /api/qhatu/checkout — crea una orden por mercado y sus sub-órdenes por puesto.
func handleCheckout(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	var req checkoutReq
	if err := e.BindBody(&req); err != nil {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "Datos inválidos.", nil)
	}
	device := deviceHash(e)
	if device == "" {
		return apiErr(e, http.StatusBadRequest, "device_missing", "No pudimos identificar tu dispositivo. Recarga la página.", nil)
	}
	phone := normalizePhone(req.ContactPhone)
	if phone == "" {
		return apiErr(e, http.StatusBadRequest, "invalid_phone", "Escribe un celular de 9 dígitos que empiece con 9.", nil)
	}
	if req.PaymentMethod != "digital_wallet" && req.PaymentMethod != "pay_at_market" {
		return apiErr(e, http.StatusBadRequest, "invalid_payment_method", "Elige un método de pago.", nil)
	}

	ctx := e.Request.Context()
	q := buildQuote(ctx, e.App, user, req, device)
	if !q.OK {
		return apiErr(e, http.StatusUnprocessableEntity, "invalid_cart",
			"Revisa tu pedido: algo cambió o falta completar.", map[string]any{"quote": q})
	}
	payAtMarket := req.PaymentMethod == "pay_at_market"
	if payAtMarket {
		if !q.PayAtMarket.Allowed {
			return apiErr(e, http.StatusForbidden, "pay_at_market_denied",
				"No puedes usar pago en mercado en este pedido. Usa billetera digital.", map[string]any{"quote": q})
		}
		if q.PayAtMarket.NeedsOTP {
			return apiErr(e, http.StatusPreconditionRequired, "otp_required",
				"Confirma tu celular con el código SMS para usar pago en mercado.", nil)
		}
	}

	groupID := "chk_" + security.RandomString(16)
	var created []createdOrder
	err = e.App.RunInTransaction(func(tx core.App) error {
		if err := registerDevice(tx, user, device); err != nil {
			return err
		}
		for _, oq := range q.Orders {
			o, err := createOrder(tx, user, oq, groupID, req.PaymentMethod, phone, device)
			if err != nil {
				return err
			}
			created = append(created, createdOrder{
				ID: o.Id, ShortID: o.GetString("customer_short_id"), MarketID: oq.MarketID,
				MarketName: oq.MarketName, Total: oq.Total, Status: o.GetString("status"),
			})
		}
		if user.GetString("phone") == "" {
			u, err := tx.FindRecordById("users", user.Id)
			if err != nil {
				return err
			}
			u.Set("phone", phone)
			return tx.Save(u)
		}
		return nil
	})
	if err != nil {
		e.App.Logger().Error("checkout falló", "error", err, "user", user.Id)
		return apiErr(e, http.StatusInternalServerError, "checkout_failed", "No pudimos registrar tu pedido. Intenta de nuevo.", nil)
	}

	res := map[string]any{"checkout_group_id": groupID, "orders": created, "total": q.Total, "payment_method": req.PaymentMethod}
	if payAtMarket {
		return e.JSON(http.StatusCreated, res)
	}

	// Billetera digital: crear el cobro en ms-payments-qr (fuera de la transacción).
	var pay struct {
		PaymentID string  `json:"payment_id"`
		Status    string  `json:"status"`
		Amount    float64 `json:"amount"`
	}
	if err := msclient.Post(ctx, paymentsURL(), "/payments",
		map[string]any{"reference": groupID, "amount": q.Total}, &pay); err != nil {
		e.App.Logger().Error("ms-payments-qr no creó el cobro", "error", err, "group", groupID)
		_ = cancelGroupUnpaid(e.App, groupID)
		return apiErr(e, http.StatusBadGateway, "payment_unavailable",
			"La pasarela de pago no responde. Tu pedido no se registró; intenta de nuevo.", nil)
	}
	if err := setGroupPaymentRef(e.App, groupID, pay.PaymentID); err != nil {
		return err
	}
	res["payment"] = pay
	return e.JSON(http.StatusCreated, res)
}

// registerDevice asocia el dispositivo al usuario en device_registry (§4.1).
func registerDevice(tx core.App, user *core.Record, device string) error {
	d, err := tx.FindFirstRecordByData("device_registry", "device_hw_id", device)
	if err != nil {
		col, err := tx.FindCollectionByNameOrId("device_registry")
		if err != nil {
			return err
		}
		d = core.NewRecord(col)
		d.Set("device_hw_id", device)
	}
	ids := d.GetStringSlice("user_ids")
	if !inList(user.Id, ids) {
		d.Set("user_ids", append(ids, user.Id))
	}
	if err := tx.Save(d); err != nil {
		return err
	}
	u, err := tx.FindRecordById("users", user.Id)
	if err != nil {
		return err
	}
	if u.GetString("device_hw_id") != device {
		u.Set("device_hw_id", device)
		return tx.Save(u)
	}
	return nil
}

// nextShortID incrementa daily_counters y devuelve VIN-042 (único por día y mercado).
func nextShortID(tx core.App, market *core.Record, date string) (string, error) {
	c, err := tx.FindFirstRecordByFilter("daily_counters", "market_id = {:m} && date = {:d}",
		map[string]any{"m": market.Id, "d": date})
	if err != nil {
		col, err := tx.FindCollectionByNameOrId("daily_counters")
		if err != nil {
			return "", err
		}
		c = core.NewRecord(col)
		c.Set("market_id", market.Id)
		c.Set("date", date)
	}
	seq := c.GetInt("last_seq") + 1
	c.Set("last_seq", seq)
	if err := tx.Save(c); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%03d", market.GetString("code_prefix"), seq), nil
}

func createOrder(tx core.App, user *core.Record, oq *orderQuote, groupID, method, phone, device string) (*core.Record, error) {
	col, err := tx.FindCollectionByNameOrId("orders")
	if err != nil {
		return nil, err
	}
	now := time.Now()
	date := businessDate(now)
	shortID, err := nextShortID(tx, oq.market, date)
	if err != nil {
		return nil, err
	}

	o := core.NewRecord(col)
	o.Set("checkout_group_id", groupID)
	o.Set("customer_id", user.Id)
	o.Set("market_id", oq.MarketID)
	o.Set("business_date", date)
	o.Set("customer_short_id", shortID)
	o.Set("delivery_type", oq.DeliveryType)
	if oq.DeliveryType != "pickup_main_gate" {
		o.Set("delivery_address", strings.TrimSpace(oq.req.DeliveryAddress))
		o.Set("delivery_reference", strings.TrimSpace(oq.req.DeliveryReference))
		if oq.req.DeliveryLat != nil && oq.req.DeliveryLng != nil {
			o.Set("delivery_lat", *oq.req.DeliveryLat)
			o.Set("delivery_lng", *oq.req.DeliveryLng)
		}
	}
	o.Set("contact_phone", phone)
	o.Set("payment_method", method)
	o.Set("payment_status", "pending")
	o.Set("items_subtotal", oq.ItemsSubtotal)
	o.Set("delivery_fee", oq.DeliveryFee)
	o.Set("total_amount", oq.Total)
	o.Set("refund_amount", 0)
	o.Set("device_id_snapshot", device)
	// Pago en mercado: autorizado ya, pasa directo a los puestos. Billetera: espera el pago.
	if method == "pay_at_market" {
		o.Set("status", "preparing_in_stalls")
	} else {
		o.Set("status", "created")
	}
	if err := tx.Save(o); err != nil {
		return nil, err
	}
	if method == "pay_at_market" {
		if err := issueQR(tx, o); err != nil {
			return nil, err
		}
	}

	// Una sub-orden por puesto con el precio pactado congelado (§4.2).
	byStall := map[string][]line{}
	var stallOrder []string
	for _, l := range oq.Lines {
		if _, ok := byStall[l.StallID]; !ok {
			stallOrder = append(stallOrder, l.StallID)
		}
		byStall[l.StallID] = append(byStall[l.StallID], l)
	}
	sort.Strings(stallOrder)
	subCol, err := tx.FindCollectionByNameOrId("sub_orders")
	if err != nil {
		return nil, err
	}
	for _, stallID := range stallOrder {
		items := make([]map[string]any, 0, len(byStall[stallID]))
		subtotal := 0.0
		for _, l := range byStall[stallID] {
			items = append(items, map[string]any{
				"product_id": l.ProductID, "name": l.Name, "unit_type": l.UnitType, "qty": l.Qty,
				"unit_price": l.UnitPrice, "line_total": l.LineTotal, "status": "pending",
			})
			subtotal = round2(subtotal + l.LineTotal)
		}
		s := core.NewRecord(subCol)
		s.Set("order_id", o.Id)
		s.Set("stall_id", stallID)
		s.Set("customer_short_id", shortID)
		s.Set("items", items)
		s.Set("subtotal", subtotal)
		s.Set("rejected_amount", 0)
		s.Set("status", "pending_vendor")
		if err := tx.Save(s); err != nil {
			return nil, err
		}
	}
	return o, nil
}

// qrToken calcula el token del QR de una orden. Es determinista (orden + created),
// así el cliente puede volver a verlo sin que el token se guarde en claro.
func qrToken(o *core.Record) (string, error) {
	created := o.GetDateTime("created").Time()
	return qrtoken.Sign([]byte(env("QR_SIGNING_SECRET", "")), qrtoken.Payload{
		OrderID: o.Id, ShortID: o.GetString("customer_short_id"),
		MarketID: o.GetString("market_id"), Exp: created.Add(QRValidity).Unix(),
	})
}

// issueQR guarda sha256(token) en la orden.
func issueQR(tx core.App, o *core.Record) error {
	token, err := qrToken(o)
	if err != nil {
		return err
	}
	o.Set("qr_token_hash", qrtoken.Hash(token))
	return tx.Save(o)
}

func groupOrders(app core.App, groupID string) ([]*core.Record, error) {
	return app.FindRecordsByFilter("orders", "checkout_group_id = {:g}", "created", 0, 0, map[string]any{"g": groupID})
}

func setGroupPaymentRef(app core.App, groupID, paymentID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		orders, err := groupOrders(tx, groupID)
		if err != nil {
			return err
		}
		for _, o := range orders {
			o.Set("payment_ref", paymentID)
			if err := tx.Save(o); err != nil {
				return err
			}
		}
		return nil
	})
}

// cancelGroupUnpaid cancela las órdenes de un checkout cuyo pago no se concretó.
func cancelGroupUnpaid(app core.App, groupID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		orders, err := groupOrders(tx, groupID)
		if err != nil {
			return err
		}
		for _, o := range orders {
			if o.GetString("status") != "created" {
				continue
			}
			o.Set("status", "cancelled")
			if err := tx.Save(o); err != nil {
				return err
			}
			if err := closeSubOrders(tx, o.Id); err != nil {
				return err
			}
		}
		return nil
	})
}

// closeSubOrders marca como rechazadas las sub-órdenes pendientes de una orden cancelada,
// para que no aparezcan a los vendedores ni disparen el timeout.
func closeSubOrders(tx core.App, orderID string) error {
	subs, err := tx.FindRecordsByFilter("sub_orders", "order_id = {:o} && status = 'pending_vendor'", "", 0, 0,
		map[string]any{"o": orderID})
	if err != nil {
		return err
	}
	for _, s := range subs {
		s.Set("status", "rejected")
		if err := tx.Save(s); err != nil {
			return err
		}
	}
	return nil
}
