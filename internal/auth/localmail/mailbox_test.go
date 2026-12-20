package localmail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
)

// Delivery is obtained through the public service, as it will be in app.
type deliveryStore struct {
	auth.CodeIssueStore
	now time.Time
}

func (f deliveryStore) LockEmailBudget(context.Context, string) error                { return nil }
func (f deliveryStore) LockFlow(context.Context, auth.Flow) (*auth.Challenge, error) { return nil, nil }
func (f deliveryStore) Now(context.Context) (time.Time, error)                       { return f.now, nil }
func (f deliveryStore) IssuancesSince(context.Context, string, time.Time) ([]time.Time, error) {
	return nil, nil
}
func (f deliveryStore) InsertChallenge(context.Context, auth.Challenge) error { return nil }

func deliveryAt(t *testing.T, now time.Time, email string) auth.Delivery {
	t.Helper()
	s, err := auth.NewService([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	_, delivery, err := s.IssueEmailCode(context.Background(), deliveryStore{now: now}, auth.IssueEmailCodeCommand{Email: email, BrowserBinding: "browser", Intent: auth.SignIn})
	if err != nil {
		t.Fatal(err)
	}
	return delivery
}

func TestMailboxDeliveryOrderingExpiryAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	mailbox := New(func() time.Time { return now })
	first := deliveryAt(t, now, "learner@example.com")
	latest := deliveryAt(t, now.Add(time.Minute), "learner@example.com")
	if _, err := mailbox.Latest(context.Background(), first.Email); !errors.Is(err, ErrNotFound) {
		t.Fatal("undelivered challenge visible in mailbox")
	}
	now = now.Add(time.Minute)
	for _, delivery := range []auth.Delivery{latest, first} {
		if err := mailbox.Send(context.Background(), delivery); err != nil {
			t.Fatal(err)
		}
	}
	value, err := mailbox.Latest(context.Background(), " Learner@Example.COM ")
	if err != nil || value.Code() != latest.Code() || value.ChallengeID != latest.ChallengeID {
		t.Fatal("delayed older send replaced newest delivery")
	}
	if _, err := mailbox.Latest(context.Background(), "other@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatal("recipient isolation failed")
	}
	if _, err := New(func() time.Time { return now }).Latest(context.Background(), first.Email); !errors.Is(err, ErrNotFound) {
		t.Fatal("mailboxes shared persistent state")
	}
	now = latest.ExpiresAt
	if _, err := mailbox.Latest(context.Background(), first.Email); !errors.Is(err, ErrNotFound) || len(mailbox.deliveries) != 0 {
		t.Fatal("expired delivery retained")
	}
	if err := mailbox.Send(context.Background(), first); err != nil || len(mailbox.deliveries) != 0 {
		t.Fatal("expired send retained")
	}
}

func TestMailboxCancellationAndConcurrentUse(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	mailbox := New(func() time.Time { return now })
	delivery := deliveryAt(t, now, "learner@example.com")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mailbox.Send(ctx, delivery); !errors.Is(err, context.Canceled) {
		t.Fatalf("send cancellation = %v", err)
	}
	if _, err := mailbox.Latest(ctx, delivery.Email); !errors.Is(err, context.Canceled) {
		t.Fatalf("read cancellation = %v", err)
	}
	var workers sync.WaitGroup
	for i := range 20 {
		value := deliveryAt(t, now, fmt.Sprintf("learner%d@example.com", i))
		workers.Add(1)
		go func() {
			defer workers.Done()
			if err := mailbox.Send(context.Background(), value); err != nil {
				t.Error(err)
			}
			if _, err := mailbox.Latest(context.Background(), value.Email); err != nil {
				t.Error(err)
			}
		}()
	}
	workers.Wait()
}
