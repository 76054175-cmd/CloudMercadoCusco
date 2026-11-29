package migrations

import (
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	m "ganigeorgiev.com/pocketbase/pocketbase/migrations"
)

// Fase 3: referencia del cobro en ms-payments-qr (necesaria para conciliar el webhook
// y para pedir reembolsos). Oculta: el cliente no la necesita.
func init() {
	m.Register(func(app core.App) error {
		orders, err := app.FindCollectionByNameOrId("orders")
		if err != nil {
			return err
		}
		orders.Fields.Add(hiddenText("payment_ref"))
		orders.AddIndex("idx_orders_payment_ref", false, "payment_ref", "payment_ref != ''")
		return app.Save(orders)
	}, func(app core.App) error {
		orders, err := app.FindCollectionByNameOrId("orders")
		if err != nil {
			return err
		}
		orders.RemoveIndex("idx_orders_payment_ref")
		orders.Fields.RemoveByName("payment_ref")
		return app.Save(orders)
	})
}
