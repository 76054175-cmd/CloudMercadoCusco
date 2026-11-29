// Servicio ms-logistics-dispatch (SIMULADO en la v1): cotización y despacho de Rappi.
//
// Fase 3: POST /quote devuelve una cotización fija (rappi_flat_fee_sim, la envía el core).
// Fase 4: el despacho (assigned → picked_up → delivered) con webhooks al core.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
	"net/http"
	"strings"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/httpx"
)

func main() {
	mux := http.NewServeMux()
	httpx.Health(mux, "ms-logistics-dispatch")
	mux.HandleFunc("POST /quote", quote)
	httpx.Serve("ms-logistics-dispatch", httpx.Env("ADDR", ":3003"), mux)
}

func quote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MarketID string  `json:"market_id"`
		Address  string  `json:"address"`
		Fee      float64 `json:"fee"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.MarketID == "" || strings.TrimSpace(in.Address) == "" || in.Fee <= 0 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	eta, _ := rand.Int(rand.Reader, big.NewInt(21))
	httpx.JSON(w, http.StatusOK, map[string]any{
		"provider":  "rappi",
		"quote_id":  "rq_" + hex.EncodeToString(b),
		"fee":       in.Fee,
		"eta_min":   35 + eta.Int64(),
		"simulated": true,
	})
}
