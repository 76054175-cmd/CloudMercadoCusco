// Servicio ms-auth-trust (SIMULADO en la v1): reglas antifraude de "Pago en mercado" y OTP SMS.
//
// No guarda datos de negocio: el core le envía los hechos (score, dispositivo, órdenes
// abiertas, montos) y los parámetros de app_settings; este servicio decide.
// El OTP vive en memoria (se pierde al reiniciar) y no se envía ningún SMS: el código
// se escribe en el log y, con APP_ENV=dev, se devuelve en la respuesta.
package main

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/httpx"
)

func main() {
	mux := http.NewServeMux()
	httpx.Health(mux, "ms-auth-trust")
	mux.HandleFunc("POST /evaluate", evaluate)

	otp := newOTPStore()
	mux.HandleFunc("POST /otp/send", otp.send)
	mux.HandleFunc("POST /otp/verify", otp.verify)

	httpx.Serve("ms-auth-trust", httpx.Env("ADDR", ":3001"), mux)
}

// ------------------------------------------------------------- evaluación

type facts struct {
	WebEnabled        bool      `json:"web_enabled"`
	AllPickup         bool      `json:"all_pickup"`
	IsBlocked         bool      `json:"is_blocked"`
	TrustScore        float64   `json:"trust_score"`
	SMSVerified       bool      `json:"sms_verified"`
	DeviceBlacklisted bool      `json:"device_blacklisted"`
	DeviceUsers       int       `json:"device_users"`
	OpenOrders        int       `json:"open_orders"`
	OrderAmounts      []float64 `json:"order_amounts"` // una por mercado del checkout
}

type rules struct {
	MinScore          float64 `json:"min_score"`
	MaxOpenOrders     int     `json:"max_open_orders"`
	MaxAmount         float64 `json:"max_amount"`
	MaxUsersPerDevice int     `json:"max_users_per_device"`
}

type reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type evaluation struct {
	Allowed  bool     `json:"allowed"`
	NeedsOTP bool     `json:"needs_otp"`
	Reasons  []reason `json:"reasons"`
}

// evaluate aplica §4.1: todas las condiciones deben cumplirse.
func evaluate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Facts facts `json:"facts"`
		Rules rules `json:"rules"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f, ru := in.Facts, in.Rules
	out := evaluation{Reasons: []reason{}}
	add := func(code, msg string) { out.Reasons = append(out.Reasons, reason{code, msg}) }

	if !f.WebEnabled {
		add("disabled", "El pago en mercado no está habilitado en la web.")
	}
	if !f.AllPickup {
		add("not_pickup", "El pago en mercado solo está disponible para recojo en la puerta principal.")
	}
	if f.IsBlocked {
		add("blocked", "Tu cuenta está bloqueada para comprar.")
	}
	if f.DeviceBlacklisted {
		add("device_blacklisted", "Este dispositivo no puede usar pago en mercado.")
	}
	if f.TrustScore < ru.MinScore {
		add("low_score", fmt.Sprintf("Tu nivel de confianza (%.0f) es menor al requerido (%.0f).", f.TrustScore, ru.MinScore))
	}
	if f.OpenOrders+len(f.OrderAmounts) > ru.MaxOpenOrders {
		if f.OpenOrders > 0 {
			add("open_orders", fmt.Sprintf("Ya tienes %d pedido(s) con pago en mercado sin recoger (máximo %d).", f.OpenOrders, ru.MaxOpenOrders))
		} else {
			add("too_many_markets", fmt.Sprintf("Con pago en mercado puedes tener como máximo %d pedido(s) abierto(s); este pago incluye %d mercados.", ru.MaxOpenOrders, len(f.OrderAmounts)))
		}
	}
	for _, a := range f.OrderAmounts {
		if a > ru.MaxAmount {
			add("amount", fmt.Sprintf("El pago en mercado admite hasta S/ %.2f por pedido.", ru.MaxAmount))
			break
		}
	}
	if f.DeviceUsers > ru.MaxUsersPerDevice {
		add("device_users", fmt.Sprintf("Este dispositivo está asociado a demasiadas cuentas (%d, máximo %d).", f.DeviceUsers, ru.MaxUsersPerDevice))
	}

	out.Allowed = len(out.Reasons) == 0
	out.NeedsOTP = out.Allowed && !f.SMSVerified
	httpx.JSON(w, http.StatusOK, out)
}

// -------------------------------------------------------------------- OTP

type otpEntry struct {
	code     string
	phone    string
	expires  time.Time
	sentAt   time.Time
	attempts int
	max      int
}

type otpStore struct {
	mu      sync.Mutex
	entries map[string]*otpEntry // por user_id
	fixed   string
	dev     bool
}

func newOTPStore() *otpStore {
	return &otpStore{
		entries: map[string]*otpEntry{},
		fixed:   os.Getenv("OTP_FIXED_CODE"),
		dev:     httpx.Env("APP_ENV", "dev") == "dev",
	}
}

func randomDigits(n int) string {
	b := make([]byte, n)
	for i := range b {
		d, _ := rand.Int(rand.Reader, big.NewInt(10))
		b[i] = byte('0' + d.Int64())
	}
	return string(b)
}

func (s *otpStore) send(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID      string `json:"user_id"`
		Phone       string `json:"phone"`
		Length      int    `json:"length"`
		TTLSec      int    `json:"ttl_sec"`
		ResendSec   int    `json:"resend_sec"`
		MaxAttempts int    `json:"max_attempts"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.UserID == "" || in.Phone == "" || in.Length < 4 || in.TTLSec <= 0 || in.MaxAttempts <= 0 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if e := s.entries[in.UserID]; e != nil {
		if wait := e.sentAt.Add(time.Duration(in.ResendSec) * time.Second).Sub(now); wait > 0 {
			httpx.JSON(w, http.StatusTooManyRequests, map[string]any{
				"error": "resend_wait", "retry_in": int(wait.Seconds()) + 1,
			})
			return
		}
	}
	code := randomDigits(in.Length)
	if s.fixed != "" {
		code = s.fixed
	}
	s.entries[in.UserID] = &otpEntry{
		code: code, phone: in.Phone, sentAt: now, max: in.MaxAttempts,
		expires: now.Add(time.Duration(in.TTLSec) * time.Second),
	}
	slog.Info("SMS simulado", "telefono", in.Phone, "codigo", code)

	res := map[string]any{"sent": true, "expires_in": in.TTLSec, "resend_in": in.ResendSec}
	if s.dev {
		res["dev_code"] = code
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (s *otpStore) verify(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		Code   string `json:"code"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[in.UserID]
	switch {
	case e == nil:
		httpx.JSON(w, http.StatusGone, map[string]string{"error": "not_sent"})
	case time.Now().After(e.expires):
		delete(s.entries, in.UserID)
		httpx.JSON(w, http.StatusGone, map[string]string{"error": "expired"})
	case e.code != in.Code:
		e.attempts++
		if e.attempts >= e.max {
			delete(s.entries, in.UserID)
			httpx.JSON(w, http.StatusGone, map[string]string{"error": "too_many_attempts"})
			return
		}
		httpx.JSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_code", "attempts_left": e.max - e.attempts})
	default:
		delete(s.entries, in.UserID)
		httpx.JSON(w, http.StatusOK, map[string]any{"verified": true, "phone": e.phone})
	}
}
