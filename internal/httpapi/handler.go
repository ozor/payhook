// Package httpapi exposes the HTTP endpoints of the service.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/ozor/payhook/internal/payment"
	"github.com/ozor/payhook/internal/signature"
	"github.com/ozor/payhook/internal/store"
)

// maxBodyBytes caps the request body; webhook payloads are small.
const maxBodyBytes = 1 << 20

// Store is what the handlers need from the storage layer.
type Store interface {
	SaveEvent(ctx context.Context, e store.Event) (inserted bool, err error)
	GetPayment(ctx context.Context, provider, paymentID string) (store.Payment, error)
}

// Handler serves the webhook and payment endpoints.
type Handler struct {
	Secrets   map[string][]byte // provider name → shared secret
	Store     Store
	Logger    *slog.Logger
	Now       func() time.Time // nil means time.Now
	Tolerance time.Duration    // 0 means signature.DefaultTolerance
}

// Routes returns the HTTP router.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/{provider}", h.receiveWebhook)
	mux.HandleFunc("GET /payments/{provider}/{id}", h.getPayment)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

// webhookBody is the JSON the provider sends. Unknown fields are ignored on
// purpose: providers add fields over time and must not break the receiver.
type webhookBody struct {
	EventID   string `json:"event_id"`
	Type      string `json:"type"`
	PaymentID string `json:"payment_id"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func (h *Handler) receiveWebhook(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	secret, ok := h.Secrets[provider]
	if !ok {
		writeError(w, http.StatusNotFound, "unknown provider")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "cannot read body")
		return
	}

	// Verify before parsing: an unauthenticated body is not worth a JSON parse.
	if err := signature.Verify(secret, body, r.Header.Get("X-Signature"), h.now(), h.tolerance()); err != nil {
		h.log().Warn("webhook rejected", "provider", provider, "reason", err)
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}

	ev, err := parseEvent(provider, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	inserted, err := h.Store.SaveEvent(r.Context(), ev)
	if err != nil {
		h.log().Error("save event", "provider", provider, "event_id", ev.EventID, "err", err)
		// 5xx makes the provider retry later, which is what we want.
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !inserted {
		// A duplicate still gets 2xx: otherwise the provider keeps retrying it.
		h.log().Info("duplicate webhook", "provider", provider, "event_id", ev.EventID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}
	h.log().Info("webhook accepted", "provider", provider, "event_id", ev.EventID, "type", ev.Type)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

func parseEvent(provider string, body []byte) (store.Event, error) {
	var b webhookBody
	if err := json.Unmarshal(body, &b); err != nil {
		return store.Event{}, errors.New("body is not valid JSON")
	}
	typ, err := payment.ParseEventType(b.Type)
	if err != nil {
		return store.Event{}, err
	}
	switch {
	case b.EventID == "" || len(b.EventID) > 255:
		return store.Event{}, errors.New("event_id is required (up to 255 characters)")
	case b.PaymentID == "" || len(b.PaymentID) > 255:
		return store.Event{}, errors.New("payment_id is required (up to 255 characters)")
	case b.Amount <= 0:
		return store.Event{}, errors.New("amount must be a positive integer in minor units")
	case !currencyRe.MatchString(b.Currency):
		return store.Event{}, fmt.Errorf("currency must be a 3-letter ISO 4217 code, got %q", b.Currency)
	}
	return store.Event{
		Provider:  provider,
		EventID:   b.EventID,
		Type:      typ,
		PaymentID: b.PaymentID,
		Amount:    b.Amount,
		Currency:  b.Currency,
		Payload:   body,
	}, nil
}

func (h *Handler) getPayment(w http.ResponseWriter, r *http.Request) {
	p, err := h.Store.GetPayment(r.Context(), r.PathValue("provider"), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		h.log().Error("get payment", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Handler) tolerance() time.Duration {
	if h.Tolerance > 0 {
		return h.Tolerance
	}
	return signature.DefaultTolerance
}

func (h *Handler) log() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
