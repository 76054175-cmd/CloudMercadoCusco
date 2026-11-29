// Package qrtoken firma y verifica el token del QR de recojo (arquitectura §4.4).
//
// Formato: base64url(payload JSON) + "." + base64url(HMAC-SHA256(payload)).
// PocketBase solo guarda Hash(token); el token en claro lo ve únicamente el cliente.
package qrtoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Payload es el contenido firmado del QR.
type Payload struct {
	OrderID  string `json:"order_id"`
	ShortID  string `json:"short_id"`
	MarketID string `json:"market_id"`
	Exp      int64  `json:"exp"` // unix, segundos
}

var (
	ErrMalformed = errors.New("qr: formato inválido")
	ErrSignature = errors.New("qr: firma inválida")
	ErrExpired   = errors.New("qr: vencido")
	ErrNoSecret  = errors.New("qr: QR_SIGNING_SECRET vacío")
)

var b64 = base64.RawURLEncoding

func mac(secret, msg []byte) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write(msg)
	return h.Sum(nil)
}

// Sign devuelve el token firmado. Es determinista: el mismo payload da el mismo token.
func Sign(secret []byte, p Payload) (string, error) {
	if len(secret) == 0 {
		return "", ErrNoSecret
	}
	body, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	enc := b64.EncodeToString(body)
	return enc + "." + b64.EncodeToString(mac(secret, []byte(enc))), nil
}

// Verify comprueba firma y vencimiento y devuelve el payload.
func Verify(secret []byte, token string, now time.Time) (Payload, error) {
	var p Payload
	if len(secret) == 0 {
		return p, ErrNoSecret
	}
	enc, sig, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || enc == "" || sig == "" {
		return p, ErrMalformed
	}
	got, err := b64.DecodeString(sig)
	if err != nil {
		return p, ErrMalformed
	}
	if !hmac.Equal(got, mac(secret, []byte(enc))) {
		return p, ErrSignature
	}
	body, err := b64.DecodeString(enc)
	if err != nil || json.Unmarshal(body, &p) != nil {
		return p, ErrMalformed
	}
	if now.Unix() > p.Exp {
		return p, ErrExpired
	}
	return p, nil
}

// Hash es el valor que se guarda en orders.qr_token_hash.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}
