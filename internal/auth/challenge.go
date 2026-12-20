package auth

import (
	"context"
	"crypto/hmac"
	"fmt"
	"sort"
	"time"
)

type Intent string

const (
	SignIn    Intent = "sign_in"
	LinkEmail Intent = "link_email"
)

// Flow identifies the originating browser, purpose and proven initiating
// session (guest for sign-in, account for linking). Email is deliberately not
// part of it: editing an address must also supersede the previous challenge.
type Flow struct {
	BrowserDigest Digest
	Intent        Intent
	SessionID     string
}

type Challenge struct {
	ID             string
	Email          string
	Flow           Flow
	CodeDigest     Digest
	CreatedAt      time.Time
	ExpiresAt      time.Time
	FailedAttempts int
	UsedAt         time.Time
}

type IssueEmailCodeCommand struct {
	Email             string
	BrowserBinding    string // High-entropy browser secret supplied by trusted app.
	Intent            Intent
	SessionCredential string // Optional guest for sign-in; required account for link.
}

type IssueEmailCodeResult struct {
	Decision
	ChallengeID string
	ResendAt    time.Time
}

type ChallengeStore interface {
	SessionStore
	// LockFlow serializes even absent flows until transaction end. Return only
	// the newest challenge, including consumed/invalidated state until expiry.
	LockFlow(context.Context, Flow) (*Challenge, error)
}

type VerificationStore interface {
	ChallengeStore
	SaveChallenge(context.Context, Challenge) error
}

type CodeIssueStore interface {
	ChallengeStore
	// LockEmailBudget serializes ALL issuances for this normalized email,
	// across browsers, sessions and intents, including an absent budget row.
	LockEmailBudget(context.Context, string) error
	// IssuancesSince returns timestamps strictly after the cutoff. Issuance
	// history is independent of challenges; consumption/invalidation/deletion
	// cannot erase it. Retain at least the entire rolling hour.
	IssuancesSince(context.Context, string, time.Time) ([]time.Time, error)
	// InsertChallenge replaces the flow's latest challenge AND appends its
	// issuance to the budget, atomically in the supplied transaction.
	InsertChallenge(context.Context, Challenge) error
}

func validIntent(intent Intent) bool { return intent == SignIn || intent == LinkEmail }

func flowFor(binding string, intent Intent, session *Session) Flow {
	flow := Flow{BrowserDigest: digest(binding), Intent: intent}
	if session != nil {
		flow.SessionID = session.ID
	}
	return flow
}

func validInitiator(intent Intent, credential string, session *Session, now time.Time) bool {
	if intent == LinkEmail {
		return liveSession(session, now) && session.AccountID != ""
	}
	if credential == "" {
		return true
	}
	return liveSession(session, now) && session.AccountID == ""
}

func (s Service) IssueEmailCode(ctx context.Context, store CodeIssueStore, cmd IssueEmailCodeCommand) (IssueEmailCodeResult, Delivery, error) {
	if err := s.validateKey(); err != nil {
		return IssueEmailCodeResult{}, Delivery{}, err
	}
	email, err := normalizeEmail(cmd.Email)
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, err
	}
	if cmd.BrowserBinding == "" || !validIntent(cmd.Intent) {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("challenge: supply browser binding and sign-in or link intent: %w", ErrInvalid)
	}
	session, err := loadSession(ctx, store, cmd.SessionCredential)
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, err
	}
	if err := store.LockEmailBudget(ctx, email); err != nil {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("lock email issuance budget: %w", err)
	}
	flow := flowFor(cmd.BrowserBinding, cmd.Intent, session)
	previous, err := store.LockFlow(ctx, flow)
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("lock challenge flow: %w", err)
	}
	now, err := store.Now(ctx)
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("sample issuance time: %w", err)
	}
	if !validInitiator(cmd.Intent, cmd.SessionCredential, session, now) {
		return IssueEmailCodeResult{Decision: Decision{Rejection: RejectedSession}}, Delivery{}, nil
	}
	if previous != nil {
		if err := validateChallenge(*previous, flow); err != nil {
			return IssueEmailCodeResult{}, Delivery{}, err
		}
		if now.Before(previous.CreatedAt.Add(ResendCooldown)) {
			return IssueEmailCodeResult{Decision: Decision{Rejection: RejectedCooldown, RetryAt: previous.CreatedAt.Add(ResendCooldown)}}, Delivery{}, nil
		}
	}
	issuances, err := store.IssuancesSince(ctx, email, now.Add(-time.Hour))
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("read email issuance budget: %w", err)
	}
	for _, at := range issuances {
		if at.After(now) || !at.After(now.Add(-time.Hour)) {
			return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("stored issuance time: %w", ErrInvalidState)
		}
	}
	if len(issuances) >= MaxHourlyIssuances {
		sort.Slice(issuances, func(i, j int) bool { return issuances[i].Before(issuances[j]) })
		return IssueEmailCodeResult{Decision: Decision{Rejection: RejectedBudget, RetryAt: issuances[len(issuances)-MaxHourlyIssuances].Add(time.Hour)}}, Delivery{}, nil
	}
	id, err := s.nextID()
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, err
	}
	code, err := newCode()
	if err != nil {
		return IssueEmailCodeResult{}, Delivery{}, err
	}
	challenge := Challenge{ID: id, Email: email, Flow: flow, CodeDigest: s.codeDigest(id, code), CreatedAt: now, ExpiresAt: now.Add(CodeLifetime)}
	if err := store.InsertChallenge(ctx, challenge); err != nil {
		return IssueEmailCodeResult{}, Delivery{}, fmt.Errorf("insert challenge and issuance: %w", err)
	}
	return IssueEmailCodeResult{ChallengeID: id, ResendAt: now.Add(ResendCooldown)}, Delivery{Email: email, ChallengeID: id, IssuedAt: now, ExpiresAt: challenge.ExpiresAt, code: code}, nil
}

type CompleteEmailCommand struct {
	ChallengeID       string
	Code              string
	BrowserBinding    string
	SessionCredential string
}

func validateChallenge(challenge Challenge, flow Flow) error {
	email, err := normalizeEmail(challenge.Email)
	if err != nil || email != challenge.Email || challenge.ID == "" || challenge.Flow != flow || !challenge.ExpiresAt.Equal(challenge.CreatedAt.Add(CodeLifetime)) || challenge.FailedAttempts < 0 || challenge.FailedAttempts > MaxFailedAttempts {
		return fmt.Errorf("stored challenge: %w", ErrInvalidState)
	}
	return nil
}

// verify shares purpose-specific verification without conflating sign-in and
// linking. A nil challenge with nil error must be committed by app.
func (s Service) verify(ctx context.Context, store VerificationStore, cmd CompleteEmailCommand, intent Intent) (*Challenge, *Session, error) {
	if err := s.validateKey(); err != nil {
		return nil, nil, err
	}
	if cmd.ChallengeID == "" || cmd.BrowserBinding == "" {
		return nil, nil, fmt.Errorf("verification: supply challenge ID and browser binding: %w", ErrInvalid)
	}
	session, err := loadSession(ctx, store, cmd.SessionCredential)
	if err != nil {
		return nil, nil, err
	}
	flow := flowFor(cmd.BrowserBinding, intent, session)
	challenge, err := store.LockFlow(ctx, flow)
	if err != nil {
		return nil, nil, fmt.Errorf("lock verification flow: %w", err)
	}
	now, err := store.Now(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("sample verification time: %w", err)
	}
	if !validInitiator(intent, cmd.SessionCredential, session, now) || challenge == nil {
		return nil, nil, nil
	}
	if err := validateChallenge(*challenge, flow); err != nil {
		return nil, nil, err
	}
	if challenge.ID != cmd.ChallengeID || !challenge.UsedAt.IsZero() || challenge.FailedAttempts >= MaxFailedAttempts || now.Before(challenge.CreatedAt) || !now.Before(challenge.ExpiresAt) {
		return nil, nil, nil
	}
	guess := s.codeDigest(challenge.ID, cmd.Code)
	if !hmac.Equal(guess[:], challenge.CodeDigest[:]) {
		challenge.FailedAttempts++
		if err := store.SaveChallenge(ctx, *challenge); err != nil {
			return nil, nil, fmt.Errorf("save failed guess: %w", err)
		}
		return nil, nil, nil
	}
	challenge.UsedAt = now
	if err := store.SaveChallenge(ctx, *challenge); err != nil {
		return nil, nil, fmt.Errorf("consume email code: %w", err)
	}
	return challenge, session, nil
}
