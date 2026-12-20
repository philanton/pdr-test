// Package localmail implements ephemeral delivery for explicitly local mode.
// It is not a challenge store. Startup must refuse to wire it in other modes.
package localmail

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
)

var ErrNotFound = errors.New("no unexpired delivered email code")

// Mailbox holds only the latest delivered code per recipient, in process memory.
// It neither sends email nor logs codes. A later private local test route may
// call Latest, but must not use it to skip normal challenge verification.
type Mailbox struct {
	mu         sync.Mutex
	deliveries map[string]auth.Delivery
	now        func() time.Time
}

func New(now func() time.Time) *Mailbox {
	return &Mailbox{deliveries: make(map[string]auth.Delivery), now: now}
}

func (m *Mailbox) Send(ctx context.Context, delivery auth.Delivery) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	now := m.now()
	m.prune(now)
	if !now.Before(delivery.ExpiresAt) {
		return nil
	}
	previous, ok := m.deliveries[delivery.Email]
	// Commit delivery can be delayed; an older issuance must not replace a
	// newer delivered code if post-commit sends arrive out of order.
	if !ok || !delivery.IssuedAt.Before(previous.IssuedAt) {
		m.deliveries[delivery.Email] = delivery
	}
	return nil
}

func (m *Mailbox) Latest(ctx context.Context, email string) (auth.Delivery, error) {
	if err := ctx.Err(); err != nil {
		return auth.Delivery{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return auth.Delivery{}, err
	}
	m.prune(m.now())
	delivery, ok := m.deliveries[strings.ToLower(strings.TrimSpace(email))]
	if !ok {
		return auth.Delivery{}, ErrNotFound
	}
	return delivery, nil
}

func (m *Mailbox) prune(now time.Time) {
	for email, delivery := range m.deliveries {
		if !now.Before(delivery.ExpiresAt) {
			delete(m.deliveries, email)
		}
	}
}

var _ auth.Sender = (*Mailbox)(nil)
