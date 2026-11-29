package qhatu

import (
	"errors"
	"net/http"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
)

// POST /api/qhatu/otp/send {phone} — envía (simula) el SMS con el código.
func handleOTPSend(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	var body struct {
		Phone string `json:"phone"`
	}
	if err := e.BindBody(&body); err != nil {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "Datos inválidos.", nil)
	}
	phone := normalizePhone(body.Phone)
	if phone == "" {
		return apiErr(e, http.StatusBadRequest, "invalid_phone", "Escribe un celular de 9 dígitos que empiece con 9.", nil)
	}
	if user.GetBool("sms_verified") {
		return e.JSON(http.StatusOK, map[string]any{"already_verified": true})
	}

	var res map[string]any
	err = msclient.Post(e.Request.Context(), authTrustURL(), "/otp/send", map[string]any{
		"user_id":      user.Id,
		"phone":        phone,
		"length":       setInt(e.App, "otp_length", 6),
		"ttl_sec":      setInt(e.App, "otp_ttl_sec", 300),
		"resend_sec":   setInt(e.App, "otp_resend_sec", 60),
		"max_attempts": setInt(e.App, "otp_max_attempts", 3),
	}, &res)
	var me *msclient.Error
	if errors.As(err, &me) && me.Code() == "resend_wait" {
		return apiErr(e, http.StatusTooManyRequests, "resend_wait", "Espera un momento antes de pedir otro código.",
			map[string]any{"retry_in": me.Body["retry_in"]})
	}
	if err != nil {
		e.App.Logger().Error("OTP send falló", "error", err)
		return apiErr(e, http.StatusBadGateway, "otp_unavailable", "No pudimos enviar el código. Intenta en un momento.", nil)
	}
	return e.JSON(http.StatusOK, res)
}

// POST /api/qhatu/otp/verify {code} — al acertar, sms_verified = true para siempre (§4.1).
func handleOTPVerify(e *core.RequestEvent) error {
	user, err := requireCustomer(e)
	if user == nil {
		return err
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := e.BindBody(&body); err != nil {
		return apiErr(e, http.StatusBadRequest, "invalid_body", "Datos inválidos.", nil)
	}
	var res struct {
		Verified bool   `json:"verified"`
		Phone    string `json:"phone"`
	}
	err = msclient.Post(e.Request.Context(), authTrustURL(), "/otp/verify",
		map[string]any{"user_id": user.Id, "code": strings.TrimSpace(body.Code)}, &res)
	var me *msclient.Error
	if errors.As(err, &me) {
		switch me.Code() {
		case "invalid_code":
			return apiErr(e, http.StatusBadRequest, "invalid_code", "Código incorrecto.",
				map[string]any{"attempts_left": me.Body["attempts_left"]})
		case "expired", "not_sent":
			return apiErr(e, http.StatusGone, "expired", "El código venció. Pide uno nuevo.", nil)
		case "too_many_attempts":
			return apiErr(e, http.StatusGone, "too_many_attempts", "Demasiados intentos. Pide un código nuevo.", nil)
		}
	}
	if err != nil || !res.Verified {
		return apiErr(e, http.StatusBadGateway, "otp_unavailable", "No pudimos verificar el código.", nil)
	}

	u, err := e.App.FindRecordById("users", user.Id)
	if err != nil {
		return err
	}
	u.Set("sms_verified", true)
	u.Set("phone", res.Phone)
	if err := e.App.Save(u); err != nil {
		return err
	}
	return e.JSON(http.StatusOK, map[string]any{"verified": true, "phone": res.Phone})
}
