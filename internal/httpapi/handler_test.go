package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ozor/payhook/internal/payment"
	"github.com/ozor/payhook/internal/signature"
	"github.com/ozor/payhook/internal/store"
)

// fakeStore keeps events in memory and dedupes by (provider, event_id).
type fakeStore struct {
	mu   sync.Mutex
	seen map[string]store.Event
}

func (f *fakeStore) SaveEvent(_ context.Context, e store.Event) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seen == nil {
		f.seen = map[string]store.Event{}
	}
	key := e.Provider + "/" + e.EventID
	if _, ok := f.seen[key]; ok {
		return false, nil
	}
	f.seen[key] = e
	return true, nil
}

func (f *fakeStore) GetPayment(_ context.Context, provider, id string) (store.Payment, error) {
	if id == "pay_1" {
		return store.Payment{Provider: provider, PaymentID: id, Status: payment.StatusCaptured, Amount: 1999, Currency: "USD"}, nil
	}
	return store.Payment{}, store.ErrNotFound
}

var (
	secret = []byte("dev-secret")
	now    = time.Unix(1_767_225_600, 0)
)

func newHandler(fs *fakeStore) http.Handler {
	h := &Handler{
		Secrets: map[string][]byte{"paybox": secret},
		Store:   fs,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:     func() time.Time { return now },
	}
	return h.Routes()
}

func post(t *testing.T, h http.Handler, path, body, sig string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if sig != "" {
		req.Header.Set("X-Signature", sig)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const validBody = `{"event_id":"evt_1","type":"payment.created","payment_id":"pay_1","amount":1999,"currency":"USD","extra":"ignored"}`

func TestWebhook(t *testing.T) {
	sign := func(b string) string { return signature.Sign(secret, []byte(b), now) }
	tests := []struct {
		name       string
		path, body string
		sig        string
		wantStatus int
	}{
		{"accepted", "/webhooks/paybox", validBody, sign(validBody), http.StatusAccepted},
		{"unknown provider", "/webhooks/acme", validBody, sign(validBody), http.StatusNotFound},
		{"no signature", "/webhooks/paybox", validBody, "", http.StatusUnauthorized},
		{"wrong signature", "/webhooks/paybox", validBody, signature.Sign([]byte("other"), []byte(validBody), now), http.StatusUnauthorized},
		{"stale signature", "/webhooks/paybox", validBody, signature.Sign(secret, []byte(validBody), now.Add(-time.Hour)), http.StatusUnauthorized},
		{"not JSON", "/webhooks/paybox", "hello", sign("hello"), http.StatusBadRequest},
		{"unknown type", "/webhooks/paybox", `{"event_id":"e","type":"payment.lost","payment_id":"p","amount":1,"currency":"USD"}`, "", http.StatusBadRequest},
		{"no event_id", "/webhooks/paybox", `{"type":"payment.created","payment_id":"p","amount":1,"currency":"USD"}`, "", http.StatusBadRequest},
		{"zero amount", "/webhooks/paybox", `{"event_id":"e","type":"payment.created","payment_id":"p","amount":0,"currency":"USD"}`, "", http.StatusBadRequest},
		{"bad currency", "/webhooks/paybox", `{"event_id":"e","type":"payment.created","payment_id":"p","amount":1,"currency":"usd"}`, "", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sig := tt.sig
			if sig == "" && tt.wantStatus == http.StatusBadRequest {
				sig = sign(tt.body)
			}
			rec := post(t, newHandler(&fakeStore{}), tt.path, tt.body, sig)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantStatus, rec.Body)
			}
		})
	}
}

func TestWebhook_DuplicateIsAcknowledged(t *testing.T) {
	h := newHandler(&fakeStore{})
	sig := signature.Sign(secret, []byte(validBody), now)

	first := post(t, h, "/webhooks/paybox", validBody, sig)
	second := post(t, h, "/webhooks/paybox", validBody, sig)

	if first.Code != http.StatusAccepted {
		t.Fatalf("first delivery: status %d, want 202", first.Code)
	}
	if second.Code != http.StatusOK || !strings.Contains(second.Body.String(), "duplicate") {
		t.Fatalf("second delivery: status %d body %s, want 200 duplicate", second.Code, second.Body)
	}
}

func TestWebhook_BodyTooLarge(t *testing.T) {
	big := `{"event_id":"` + strings.Repeat("x", maxBodyBytes) + `"}`
	rec := post(t, newHandler(&fakeStore{}), "/webhooks/paybox", big, "t=1,v1=00")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
}

func TestGetPayment(t *testing.T) {
	h := newHandler(&fakeStore{})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/payments/paybox/pay_1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var p store.Payment
	if err := json.NewDecoder(bytes.NewReader(rec.Body.Bytes())).Decode(&p); err != nil || p.Status != payment.StatusCaptured {
		t.Fatalf("payment = %+v (err %v), want status captured", p, err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/payments/paybox/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
