// Package qhatu implementa las rutas de negocio /api/qhatu/* del core (checkout, OTP,
// pagos simulados, comprobantes). Las colecciones orders/sub_orders no se pueden
// crear ni modificar por la API REST: todo pasa por aquí (arquitectura §3.1–3.2).
package qhatu

import (
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/core/settings"
)

// QRValidity es la vigencia del QR desde la creación de la orden. Cubre el peor caso de
// pickup_deadline (cierre del día siguiente + 2 h) más 24 h de margen (§4.4).
// Es fija (no un app_setting) porque el token se recalcula a partir de ella.
const QRValidity = 72 * time.Hour

var (
	lima      = mustLoad("America/Lima")
	devicePat = regexp.MustCompile(`^[a-f0-9]{64}$`)
	phonePat  = regexp.MustCompile(`^9\d{8}$`)
	hhmmPat   = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)
)

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// round2 redondea a céntimos.
func round2(v float64) float64 { return math.Round(v*100) / 100 }

func businessDate(now time.Time) string { return now.In(lima).Format("2006-01-02") }

func minutesOf(hhmm string) (int, bool) {
	m := hhmmPat.FindStringSubmatch(hhmm)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mm, _ := strconv.Atoi(m[2])
	return h*60 + mm, true
}

// checkoutOpen indica si el mercado acepta pedidos ahora: entre open_time y close_time − 1 h (§4.4).
func checkoutOpen(market *core.Record, now time.Time) (bool, string) {
	open, ok1 := minutesOf(market.GetString("open_time"))
	closeM, ok2 := minutesOf(market.GetString("close_time"))
	if !ok1 || !ok2 {
		return true, ""
	}
	t := now.In(lima)
	cur := t.Hour()*60 + t.Minute()
	last := closeM - 60
	if cur >= open && cur < last {
		return true, ""
	}
	return false, fmt.Sprintf("El mercado %s recibe pedidos de %s a %02d:%02d (hora de Lima).",
		market.GetString("name"), market.GetString("open_time"), last/60, last%60)
}

// ignoreHours permite probar fuera de horario en desarrollo (QHATU_DEV_IGNORE_HOURS=true).
func ignoreHours() bool {
	return env("APP_ENV", "dev") == "dev" && os.Getenv("QHATU_DEV_IGNORE_HOURS") == "true"
}

func setInt(app core.App, key string, fallback int) int {
	return int(settings.Float(app, key, float64(fallback)))
}

// apiErr responde un error de negocio con un código estable para el frontend.
func apiErr(e *core.RequestEvent, status int, code, message string, extra map[string]any) error {
	body := map[string]any{"status": status, "code": code, "message": message}
	for k, v := range extra {
		body[k] = v
	}
	return e.JSON(status, body)
}

// requireCustomer valida que quien llama sea un cliente no bloqueado.
func requireCustomer(e *core.RequestEvent) (*core.Record, error) {
	u := e.Auth
	if u == nil || u.Collection().Name != "users" {
		return nil, apiErr(e, http.StatusUnauthorized, "auth_required", "Inicia sesión para continuar.", nil)
	}
	if u.GetString("role") != "customer" {
		return nil, apiErr(e, http.StatusForbidden, "customers_only", "Solo las cuentas de cliente pueden comprar.", nil)
	}
	return u, nil
}

// deviceHash lee X-Device-Id (SHA-256 hex del identificador del dispositivo, §4.1).
func deviceHash(e *core.RequestEvent) string {
	h := strings.ToLower(strings.TrimSpace(e.Request.Header.Get("X-Device-Id")))
	if devicePat.MatchString(h) {
		return h
	}
	return ""
}

// internalOK valida X-Internal-Secret de los webhooks de microservicios.
func internalOK(e *core.RequestEvent) bool {
	secret := os.Getenv("INTERNAL_SECRET")
	got := e.Request.Header.Get("X-Internal-Secret")
	return secret != "" && subtle.ConstantTimeCompare([]byte(secret), []byte(got)) == 1
}

// normalizePhone deja solo el celular de 9 dígitos: "+51 987 654 321" -> "987654321".
// Devuelve "" si no es un celular peruano válido.
func normalizePhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && strings.HasPrefix(d, "51") {
		d = d[2:]
	}
	if !phonePat.MatchString(d) {
		return ""
	}
	return d
}

func inList(v string, list []string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func msURL(key, fallback string) string { return strings.TrimRight(env(key, fallback), "/") }

var (
	authTrustURL = func() string { return msURL("MS_AUTH_TRUST_URL", "http://ms-auth-trust:3001") }
	paymentsURL  = func() string { return msURL("MS_PAYMENTS_QR_URL", "http://ms-payments-qr:3002") }
	logisticsURL = func() string { return msURL("MS_LOGISTICS_URL", "http://ms-logistics-dispatch:3003") }
)
