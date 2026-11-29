package qhatu

import (
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Register agrega las rutas /api/qhatu/* de la Fase 3.
func Register(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		auth := apis.RequireAuth("users")
		limit := apis.BodyLimit(64 << 10)

		se.Router.POST("/api/qhatu/checkout/preview", handlePreview).Bind(auth, limit)
		se.Router.POST("/api/qhatu/checkout", handleCheckout).Bind(auth, limit)
		se.Router.POST("/api/qhatu/otp/send", handleOTPSend).Bind(auth, limit)
		se.Router.POST("/api/qhatu/otp/verify", handleOTPVerify).Bind(auth, limit)
		se.Router.POST("/api/qhatu/payments/{group}/simulate", handlePaymentSimulate).Bind(auth, limit)
		se.Router.GET("/api/qhatu/orders/{id}/qr", handleOrderQR).Bind(auth)
		se.Router.POST("/api/qhatu/orders/{id}/cancel", handleOrderCancel).Bind(auth, limit)

		// Webhooks de microservicios: autenticados con X-Internal-Secret, no con usuario.
		se.Router.POST("/api/qhatu/internal/payments", handlePaymentWebhook).Bind(limit)
		return se.Next()
	})
}
