// Servicio ms-payments-qr (SIMULADO en la v1): pasarela de billetera digital (Yape/Plin) y reembolsos.
//
// Flujo: el core crea un cobro (POST /payments). El cliente ve el simulador y pulsa
// Aprobar/Rechazar; el core llama a POST /payments/{id}/simulate y este servicio
// notifica el resultado al core con un webhook (POST /api/qhatu/internal/payments).
// Los cobros viven en memoria: al reiniciar el servicio se pierden los pendientes.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/httpx"
	"github.com/76054175-cmd/CloudMercadoCusco/backend/shared/msclient"
)

type payment struct {
	ID        string    `json:"payment_id"`
	Reference string    `json:"reference"` // checkout_group_id
	Amount    float64   `json:"amount"`
	Status    string    `json:"status"` // pending | approved | rejected
	CreatedAt time.Time `json:"created_at"`
}

type server struct {
	mu       sync.Mutex
	payments map[string]*payment
	coreURL  string
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func main() {
	s := &server{
		payments: map[string]*payment{},
		coreURL:  httpx.Env("CORE_INTERNAL_URL", "http://core:8090"),
	}
	mux := http.NewServeMux()
	httpx.Health(mux, "ms-payments-qr")
	mux.HandleFunc("POST /payments", s.create)
	mux.HandleFunc("POST /payments/{id}/simulate", s.simulate)
	mux.HandleFunc("POST /refunds", s.refund)
	httpx.Serve("ms-payments-qr", httpx.Env("ADDR", ":3002"), mux)
}

func (s *server) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reference string  `json:"reference"`
		Amount    float64 `json:"amount"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Reference == "" || in.Amount <= 0 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	p := &payment{ID: newID("pay_"), Reference: in.Reference, Amount: in.Amount, Status: "pending", CreatedAt: time.Now()}
	s.mu.Lock()
	s.payments[p.ID] = p
	s.mu.Unlock()
	slog.Info("cobro simulado creado", "payment_id", p.ID, "reference", p.Reference, "amount", p.Amount)
	httpx.JSON(w, http.StatusCreated, p)
}

// simulate decide el cobro (lo que en la vida real haría el cliente en su app de Yape)
// y avisa al core antes de responder, así el core ya está actualizado al volver.
func (s *server) simulate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approve bool `json:"approve"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	p := s.payments[r.PathValue("id")]
	if p == nil {
		s.mu.Unlock()
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	if p.Status != "pending" {
		s.mu.Unlock()
		httpx.JSON(w, http.StatusConflict, map[string]string{"error": "already_" + p.Status})
		return
	}
	p.Status = "rejected"
	if in.Approve {
		p.Status = "approved"
	}
	snapshot := *p
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if err := msclient.Post(ctx, s.coreURL, "/api/qhatu/internal/payments", snapshot, nil); err != nil {
		slog.Error("webhook de pago falló", "payment_id", p.ID, "error", err)
		httpx.JSON(w, http.StatusBadGateway, map[string]string{"error": "webhook_failed"})
		return
	}
	slog.Info("cobro simulado decidido", "payment_id", p.ID, "status", snapshot.Status)
	httpx.JSON(w, http.StatusOK, snapshot)
}

func (s *server) refund(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PaymentID string  `json:"payment_id"`
		Amount    float64 `json:"amount"`
		Reason    string  `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Amount <= 0 {
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_amount"})
		return
	}
	ref := newID("rf_")
	slog.Info("reembolso simulado", "refund_id", ref, "payment_id", in.PaymentID, "amount", in.Amount, "reason", in.Reason)
	httpx.JSON(w, http.StatusOK, map[string]any{"refund_id": ref, "status": "processed"})
}
