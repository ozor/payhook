// Package store keeps webhook events and payments in PostgreSQL.
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ozor/payhook/internal/payment"
)

//go:embed schema.sql
var schema string

// ErrNotFound is returned when a payment does not exist.
var ErrNotFound = errors.New("store: not found")

// Event is a validated webhook event, ready to be stored.
type Event struct {
	Provider  string
	EventID   string
	Type      payment.EventType
	PaymentID string
	Amount    int64  // minor units
	Currency  string // ISO 4217, e.g. "USD"
	Payload   []byte // raw request body (valid JSON)
}

// Payment is the current state of a payment.
type Payment struct {
	Provider  string         `json:"provider"`
	PaymentID string         `json:"payment_id"`
	Status    payment.Status `json:"status"`
	Amount    int64          `json:"amount"`
	Currency  string         `json:"currency"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Store is a PostgreSQL-backed store. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a connection pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Migrate creates the tables if they do not exist yet. It is idempotent.
// A real service would use a migration tool (goose, golang-migrate);
// one embedded file is enough for this project.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, schema); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// GetPayment returns the current state of a payment or ErrNotFound.
func (s *Store) GetPayment(ctx context.Context, provider, paymentID string) (Payment, error) {
	p := Payment{Provider: provider, PaymentID: paymentID}
	err := s.pool.QueryRow(ctx,
		`SELECT status, amount, currency, updated_at
		   FROM payments
		  WHERE provider = $1 AND payment_id = $2`,
		provider, paymentID,
	).Scan(&p.Status, &p.Amount, &p.Currency, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("get payment: %w", err)
	}
	return p, nil
}
