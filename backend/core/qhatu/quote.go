package qhatu

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/core/settings"
	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
)

const (
	maxMarkets   = 5
	maxLines     = 60
	maxQty       = 99
	minAddrChars = 5
)

// --------------------------------------------------------------- petición

type itemReq struct {
	ProductID string `json:"product_id"`
	Qty       int    `json:"qty"`
}

type orderReq struct {
	MarketID          string    `json:"market_id"`
	DeliveryType      string    `json:"delivery_type"`
	DeliveryAddress   string    `json:"delivery_address"`
	DeliveryReference string    `json:"delivery_reference"`
	DeliveryLat       *float64  `json:"delivery_lat"`
	DeliveryLng       *float64  `json:"delivery_lng"`
	Items             []itemReq `json:"items"`
}

type checkoutReq struct {
	Orders        []orderReq `json:"orders"`
	PaymentMethod string     `json:"payment_method"`
	ContactPhone  string     `json:"contact_phone"`
}

// -------------------------------------------------------------- respuesta

type issue struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	ProductID string `json:"product_id,omitempty"`
}

// line es una línea con el precio vigente en la BD (nunca el que manda el cliente).
type line struct {
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	UnitType  string  `json:"unit_type"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	LineTotal float64 `json:"line_total"`
	StallID   string  `json:"stall_id"`
	StallName string  `json:"stall_name"`
}

type deliveryOption struct {
	Type      string  `json:"type"`
	Available bool    `json:"available"`
	Fee       float64 `json:"fee"`
	Estimated bool    `json:"estimated,omitempty"` // tarifa referencial hasta cotizar con dirección
}

type orderQuote struct {
	MarketID        string           `json:"market_id"`
	MarketName      string           `json:"market_name"`
	DeliveryType    string           `json:"delivery_type"`
	DeliveryOptions []deliveryOption `json:"delivery_options"`
	DeliveryETA     int              `json:"delivery_eta_min,omitempty"`
	Lines           []line           `json:"lines"`
	ItemsSubtotal   float64          `json:"items_subtotal"`
	DeliveryFee     float64          `json:"delivery_fee"`
	Total           float64          `json:"total"`
	Issues          []issue          `json:"issues"`

	req    orderReq
	market *core.Record
}

type evaluation struct {
	Allowed  bool    `json:"allowed"`
	NeedsOTP bool    `json:"needs_otp"`
	Reasons  []issue `json:"reasons"`
}

type quote struct {
	OK           bool          `json:"ok"`
	Orders       []*orderQuote `json:"orders"`
	Total        float64       `json:"total"`
	Issues       []issue       `json:"issues"`
	PayAtMarket  evaluation    `json:"pay_at_market"`
	HoursIgnored bool          `json:"hours_ignored,omitempty"`
	SMSVerified  bool          `json:"sms_verified"`
}

func (q *quote) valid() bool {
	if len(q.Issues) > 0 {
		return false
	}
	for _, o := range q.Orders {
		if len(o.Issues) > 0 {
			return false
		}
	}
	return true
}

// buildQuote valida el carrito contra la BD y calcula montos y elegibilidad de pago.
// No escribe nada: la usan tanto la vista previa como el checkout.
func buildQuote(ctx context.Context, app core.App, user *core.Record, req checkoutReq, device string) *quote {
	q := &quote{Orders: []*orderQuote{}, Issues: []issue{}, SMSVerified: user.GetBool("sms_verified")}
	now := time.Now()

	if user.GetBool("is_blocked") {
		q.Issues = append(q.Issues, issue{Code: "blocked", Message: "Tu cuenta está bloqueada para comprar. Comunícate con el mercado."})
	}
	if len(req.Orders) == 0 {
		q.Issues = append(q.Issues, issue{Code: "empty", Message: "Tu carrito está vacío."})
	}
	if len(req.Orders) > maxMarkets {
		q.Issues = append(q.Issues, issue{Code: "too_many_markets", Message: fmt.Sprintf("Puedes pagar hasta %d mercados a la vez.", maxMarkets)})
		req.Orders = req.Orders[:maxMarkets]
	}

	seenMarket := map[string]bool{}
	minOrder := settings.Float(app, "min_order_amount", 10)
	for _, or := range req.Orders {
		oq := &orderQuote{MarketID: or.MarketID, DeliveryType: or.DeliveryType, Lines: []line{}, Issues: []issue{}, req: or}
		q.Orders = append(q.Orders, oq)
		add := func(code, msg, pid string) {
			oq.Issues = append(oq.Issues, issue{Code: code, Message: msg, ProductID: pid})
		}

		if seenMarket[or.MarketID] {
			add("duplicate_market", "El mercado aparece dos veces en el pedido.", "")
			continue
		}
		seenMarket[or.MarketID] = true

		market, err := app.FindRecordById("markets", or.MarketID)
		if err != nil || !market.GetBool("active") {
			add("market_unavailable", "Este mercado no está disponible.", "")
			continue
		}
		oq.market = market
		oq.MarketName = market.GetString("name")

		if open, msg := checkoutOpen(market, now); !open {
			if ignoreHours() {
				q.HoursIgnored = true
			} else {
				add("market_closed", msg, "")
			}
		}

		quoteLines(app, oq, or, add)

		if oq.ItemsSubtotal < minOrder {
			add("min_order", fmt.Sprintf("El pedido mínimo en %s es S/ %.2f (sin envío). Te faltan S/ %.2f.",
				oq.MarketName, minOrder, round2(minOrder-oq.ItemsSubtotal)), "")
		}

		quoteDelivery(ctx, app, oq, or, add)
		oq.Total = round2(oq.ItemsSubtotal + oq.DeliveryFee)
		q.Total = round2(q.Total + oq.Total)
	}

	q.PayAtMarket = evaluatePayAtMarket(ctx, app, user, q, device)
	q.OK = q.valid()
	return q
}

func quoteLines(app core.App, oq *orderQuote, or orderReq, add func(code, msg, pid string)) {
	if len(or.Items) == 0 {
		add("empty_market", "No hay productos para este mercado.", "")
		return
	}
	if len(or.Items) > maxLines {
		add("too_many_lines", fmt.Sprintf("Máximo %d productos distintos por mercado.", maxLines), "")
		return
	}
	stalls := map[string]*core.Record{}
	seen := map[string]bool{}
	for _, it := range or.Items {
		if seen[it.ProductID] {
			add("duplicate_item", "Un producto aparece dos veces.", it.ProductID)
			continue
		}
		seen[it.ProductID] = true
		if it.Qty < 1 || it.Qty > maxQty {
			add("invalid_qty", fmt.Sprintf("La cantidad debe estar entre 1 y %d.", maxQty), it.ProductID)
			continue
		}
		p, err := app.FindRecordById("products", it.ProductID)
		if err != nil {
			add("product_gone", "Un producto ya no está publicado.", it.ProductID)
			continue
		}
		stallID := p.GetString("stall_id")
		stall, ok := stalls[stallID]
		if !ok {
			stall, _ = app.FindRecordById("stalls", stallID)
			stalls[stallID] = stall
		}
		switch {
		case stall == nil || !stall.GetBool("active"):
			add("stall_inactive", fmt.Sprintf("%s: el puesto no está atendiendo.", p.GetString("name")), it.ProductID)
			continue
		case stall.GetString("market_id") != oq.MarketID:
			add("wrong_market", fmt.Sprintf("%s no pertenece a este mercado.", p.GetString("name")), it.ProductID)
			continue
		case !p.GetBool("in_stock"):
			add("out_of_stock", fmt.Sprintf("%s se agotó.", p.GetString("name")), it.ProductID)
			continue
		}
		price := round2(p.GetFloat("price"))
		l := line{
			ProductID: p.Id, Name: p.GetString("name"), UnitType: p.GetString("unit_type"),
			Qty: it.Qty, UnitPrice: price, LineTotal: round2(price * float64(it.Qty)),
			StallID: stall.Id, StallName: stall.GetString("name"),
		}
		oq.Lines = append(oq.Lines, l)
		oq.ItemsSubtotal = round2(oq.ItemsSubtotal + l.LineTotal)
	}
}

func quoteDelivery(ctx context.Context, app core.App, oq *orderQuote, or orderReq, add func(code, msg, pid string)) {
	m := oq.market
	rappiFee := settings.Float(app, "rappi_flat_fee_sim", 8)
	oq.DeliveryOptions = []deliveryOption{
		{Type: "pickup_main_gate", Available: true, Fee: 0},
		{Type: "market_delivery", Available: m.GetBool("has_own_delivery"), Fee: round2(m.GetFloat("delivery_fee"))},
		{Type: "rappi_delivery", Available: m.GetBool("rappi_enabled"), Fee: rappiFee, Estimated: true},
	}

	var chosen *deliveryOption
	for i := range oq.DeliveryOptions {
		if oq.DeliveryOptions[i].Type == or.DeliveryType {
			chosen = &oq.DeliveryOptions[i]
		}
	}
	if chosen == nil {
		oq.DeliveryType = "pickup_main_gate"
		chosen = &oq.DeliveryOptions[0]
		if or.DeliveryType != "" {
			add("invalid_delivery", "Tipo de entrega no válido.", "")
		}
	}
	if !chosen.Available {
		add("delivery_unavailable", "Este mercado no ofrece ese tipo de entrega.", "")
		return
	}
	if chosen.Type == "pickup_main_gate" {
		return
	}

	addr := strings.TrimSpace(or.DeliveryAddress)
	if len([]rune(addr)) < minAddrChars {
		add("address_required", "Escribe la dirección de entrega.", "")
	}
	if len([]rune(strings.TrimSpace(or.DeliveryReference))) < 3 {
		add("reference_required", "Escribe una referencia para encontrar la dirección.", "")
	}
	oq.DeliveryFee = chosen.Fee

	if chosen.Type == "rappi_delivery" && len([]rune(addr)) >= minAddrChars {
		var res struct {
			Fee    float64 `json:"fee"`
			ETAMin int     `json:"eta_min"`
		}
		err := msclient.Post(ctx, logisticsURL(), "/quote",
			map[string]any{"market_id": m.Id, "address": addr, "fee": rappiFee}, &res)
		if err != nil {
			app.Logger().Warn("cotización Rappi falló", "error", err)
			add("rappi_unavailable", "Rappi no responde en este momento. Elige otra forma de entrega.", "")
			return
		}
		chosen.Fee, chosen.Estimated = round2(res.Fee), false
		oq.DeliveryFee, oq.DeliveryETA = chosen.Fee, res.ETAMin
	}
}

// evaluatePayAtMarket reúne los hechos y consulta a ms-auth-trust (§4.1).
func evaluatePayAtMarket(ctx context.Context, app core.App, user *core.Record, q *quote, device string) evaluation {
	deny := func(code, msg string) evaluation {
		return evaluation{Reasons: []issue{{Code: code, Message: msg}}}
	}
	if device == "" {
		return deny("device_missing", "No pudimos identificar tu dispositivo.")
	}

	allPickup := len(q.Orders) > 0
	amounts := make([]float64, 0, len(q.Orders))
	for _, o := range q.Orders {
		allPickup = allPickup && o.DeliveryType == "pickup_main_gate"
		amounts = append(amounts, o.Total)
	}

	blacklisted, deviceUsers := false, 1
	if d, err := app.FindFirstRecordByData("device_registry", "device_hw_id", device); err == nil {
		blacklisted = d.GetBool("blacklisted")
		ids := d.GetStringSlice("user_ids")
		deviceUsers = len(ids)
		if !inList(user.Id, ids) {
			deviceUsers++
		}
	}

	open, err := countOpenPayAtMarket(app, user.Id)
	if err != nil {
		return deny("internal", "No pudimos revisar tus pedidos abiertos.")
	}

	in := map[string]any{
		"facts": map[string]any{
			"web_enabled":        settings.Bool(app, "pay_at_market_web_enabled", true),
			"all_pickup":         allPickup,
			"is_blocked":         user.GetBool("is_blocked"),
			"trust_score":        user.GetFloat("trust_score"),
			"sms_verified":       user.GetBool("sms_verified"),
			"device_blacklisted": blacklisted,
			"device_users":       deviceUsers,
			"open_orders":        open,
			"order_amounts":      amounts,
		},
		"rules": map[string]any{
			"min_score":            settings.Float(app, "pay_at_market_min_score", 80),
			"max_open_orders":      setInt(app, "pay_at_market_max_open_orders", 1),
			"max_amount":           settings.Float(app, "pay_at_market_max_amount", 150),
			"max_users_per_device": setInt(app, "max_users_per_device", 3),
		},
	}
	var out evaluation
	if err := msclient.Post(ctx, authTrustURL(), "/evaluate", in, &out); err != nil {
		app.Logger().Warn("ms-auth-trust no responde", "error", err)
		return deny("trust_unavailable", "La verificación de confianza no está disponible; usa billetera digital.")
	}
	if out.Reasons == nil {
		out.Reasons = []issue{}
	}
	return out
}

func countOpenPayAtMarket(app core.App, userID string) (int, error) {
	recs, err := app.FindRecordsByFilter("orders",
		"customer_id = {:u} && payment_method = 'pay_at_market' && (status = 'created' || status = 'preparing_in_stalls' || status = 'ready_at_main_gate' || status = 'dispatched')",
		"", 0, 0, map[string]any{"u": userID})
	return len(recs), err
}
