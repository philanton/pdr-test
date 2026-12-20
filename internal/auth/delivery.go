package auth

import (
	"context"
	"time"
)

// Delivery is a pending side effect, separate from the safe issuance result.
// App sends it only after commit. Do not serialize it as an ordinary response.
// The plaintext is private to prevent accidental JSON serialization, and both
// standard formatting forms redact it. Code is for sender implementations only.
type Delivery struct {
	Email       string
	ChallengeID string
	IssuedAt    time.Time
	ExpiresAt   time.Time
	code        string
}

func (d Delivery) Code() string     { return d.code }
func (d Delivery) String() string   { return "auth.Delivery{redacted}" }
func (d Delivery) GoString() string { return d.String() }

type Sender interface {
	Send(context.Context, Delivery) error
}
