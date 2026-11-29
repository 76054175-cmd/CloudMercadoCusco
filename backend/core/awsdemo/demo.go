package awsdemo

import (
	"net/http"
	"os"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// demoUser es un usuario de data/seed/users.dev.json que puede entrar sin contraseña.
type demoUser struct {
	Email string `json:"email"`
	Label string `json:"label"`
}

var demoUsers = []demoUser{
	{"cliente1@qhatu.test", "Cliente con SMS verificado"},
	{"cliente2@qhatu.test", "Cliente sin SMS (pide código)"},
	{"admin@qhatu.test", "Administrador (panel AWS)"},
}

// demoEnabled: QHATU_DEMO_LOGIN=true. Pensado para la demostración académica y desarrollo;
// nunca activarlo con usuarios reales.
func demoEnabled() bool { return strings.EqualFold(os.Getenv("QHATU_DEMO_LOGIN"), "true") }

// registerDemoLogin expone:
//
//	GET  /api/qhatu/config      -> { demo_login, demo_users }
//	POST /api/qhatu/demo/login  -> token de PocketBase para un usuario de demostración
//
// Reemplaza el login rápido que antes solo existía en `vite dev`, para que la
// demostración funcione también con la build de producción en EC2 (sin Google).
func registerDemoLogin(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.Router.GET("/api/qhatu/config", func(e *core.RequestEvent) error {
			users := []demoUser{}
			if demoEnabled() {
				users = demoUsers
			}
			return e.JSON(http.StatusOK, map[string]any{"demo_login": demoEnabled(), "demo_users": users})
		})

		se.Router.POST("/api/qhatu/demo/login", func(e *core.RequestEvent) error {
			if !demoEnabled() {
				return e.NotFoundError("", nil)
			}
			var body struct {
				Email string `json:"email"`
			}
			if err := e.BindBody(&body); err != nil {
				return e.BadRequestError("Datos inválidos.", nil)
			}
			allowed := false
			for _, u := range demoUsers {
				allowed = allowed || strings.EqualFold(u.Email, body.Email)
			}
			if !allowed {
				return e.ForbiddenError("Usuario no habilitado para la demostración.", nil)
			}
			rec, err := e.App.FindAuthRecordByEmail("users", body.Email)
			if err != nil {
				return e.NotFoundError("El usuario de demostración no existe (¿se cargó data/seed con APP_ENV=dev?).", nil)
			}
			return apis.RecordAuthResponse(e, rec, "demo", nil)
		}).Bind(apis.BodyLimit(4 << 10))
		return se.Next()
	})
}
