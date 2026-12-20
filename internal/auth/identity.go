package auth

import (
	"context"
	"fmt"
	"time"
)

type Account struct {
	ID        string
	CreatedAt time.Time
}

type EmailIdentity struct {
	ID        string
	AccountID string
	Email     string // Normalized verified email is both subject and display address.
	CreatedAt time.Time
}

type EmailIdentityStore interface {
	// LockEmailIdentity serializes the normalized subject even when absent.
	// All identity writers (including future Google verified-email writes)
	// must share this lock to serialize duplicate-account checks.
	LockEmailIdentity(context.Context, string) error
	EmailIdentity(context.Context, string) (*EmailIdentity, error)
	InsertEmailIdentity(context.Context, EmailIdentity) error
}

type EmailSignInStore interface {
	VerificationStore
	EmailIdentityStore
	// HasVerifiedEmail checks verified addresses across ALL providers. It is
	// only called after code verification and an absent exact subject match.
	HasVerifiedEmail(context.Context, string) (bool, error)
	InsertAccount(context.Context, Account) error
	InsertSession(context.Context, Session) error
	RevokeSession(context.Context, string, time.Time) error
}

type EmailLinkStore interface {
	VerificationStore
	EmailIdentityStore
	// LockAccount serializes provider-slot checks and inserts across flows.
	LockAccount(context.Context, string) error
	AccountEmailIdentity(context.Context, string) (*EmailIdentity, error)
}

type EmailSignInResult struct {
	SessionResult
	AccountCreated bool
	// ProvenGuestSessionID is supplied only from a live credential, never an
	// input owner ID. App must recheck the active-exam gate for this owner in
	// this same transaction. Only AccountCreated permits eligible ended-exam
	// import; auth never implements exam policy or performs the import.
	ProvenGuestSessionID string
}

type EmailLinkResult struct {
	Decision
	AccountID     string
	Email         string
	AlreadyLinked bool
}

func (s Service) CompleteEmailSignIn(ctx context.Context, store EmailSignInStore, cmd CompleteEmailCommand) (EmailSignInResult, error) {
	challenge, guest, err := s.verify(ctx, store, cmd, SignIn)
	if err != nil {
		return EmailSignInResult{}, err
	}
	if challenge == nil {
		return EmailSignInResult{SessionResult: SessionResult{Decision: Decision{Rejection: RejectedVerification}}}, nil
	}
	if err := store.LockEmailIdentity(ctx, challenge.Email); err != nil {
		return EmailSignInResult{}, fmt.Errorf("lock email identity: %w", err)
	}
	identity, err := store.EmailIdentity(ctx, challenge.Email)
	if err != nil {
		return EmailSignInResult{}, fmt.Errorf("read email identity: %w", err)
	}
	// Identity locks can wait; session validity and the fresh session lifetime
	// use fresh time after all locks, rather than the earlier challenge time.
	now, err := store.Now(ctx)
	if err != nil {
		return EmailSignInResult{}, fmt.Errorf("sample sign-in time: %w", err)
	}
	if !now.Before(challenge.ExpiresAt) {
		return EmailSignInResult{SessionResult: SessionResult{Decision: Decision{Rejection: RejectedVerification}}}, nil
	}
	if guest != nil && !liveSession(guest, now) {
		return EmailSignInResult{SessionResult: SessionResult{Decision: Decision{Rejection: RejectedSession}}}, nil
	}
	accountID := ""
	created := identity == nil
	if identity != nil {
		if err := validateIdentity(*identity, challenge.Email, ""); err != nil {
			return EmailSignInResult{}, err
		}
		accountID = identity.AccountID
	} else {
		match, err := store.HasVerifiedEmail(ctx, challenge.Email)
		if err != nil {
			return EmailSignInResult{}, fmt.Errorf("check verified email conflict: %w", err)
		}
		if match {
			return EmailSignInResult{SessionResult: SessionResult{Decision: Decision{Rejection: RejectedOriginalMethod}}}, nil
		}
		accountID, err = s.nextID()
		if err != nil {
			return EmailSignInResult{}, err
		}
		identityID, err := s.nextID()
		if err != nil {
			return EmailSignInResult{}, err
		}
		if err := store.InsertAccount(ctx, Account{ID: accountID, CreatedAt: now}); err != nil {
			return EmailSignInResult{}, fmt.Errorf("insert account: %w", err)
		}
		if err := store.InsertEmailIdentity(ctx, EmailIdentity{ID: identityID, AccountID: accountID, Email: challenge.Email, CreatedAt: now}); err != nil {
			return EmailSignInResult{}, fmt.Errorf("insert email identity: %w", err)
		}
	}
	session, credential, err := s.makeSession(accountID, now, AccountSessionLifetime)
	if err != nil {
		return EmailSignInResult{}, err
	}
	if err := store.InsertSession(ctx, session); err != nil {
		return EmailSignInResult{}, fmt.Errorf("insert account session: %w", err)
	}
	result := EmailSignInResult{SessionResult: SessionResult{Session: sessionView(session), Credential: credential}, AccountCreated: created}
	if guest != nil {
		if err := store.RevokeSession(ctx, guest.ID, now); err != nil {
			return EmailSignInResult{}, fmt.Errorf("retire guest credential: %w", err)
		}
		result.ProvenGuestSessionID = guest.ID
	}
	return result, nil
}

func (s Service) CompleteEmailLink(ctx context.Context, store EmailLinkStore, cmd CompleteEmailCommand) (EmailLinkResult, error) {
	challenge, session, err := s.verify(ctx, store, cmd, LinkEmail)
	if err != nil {
		return EmailLinkResult{}, err
	}
	if challenge == nil {
		return EmailLinkResult{Decision: Decision{Rejection: RejectedVerification}}, nil
	}
	if err := store.LockEmailIdentity(ctx, challenge.Email); err != nil {
		return EmailLinkResult{}, fmt.Errorf("lock link email identity: %w", err)
	}
	if err := store.LockAccount(ctx, session.AccountID); err != nil {
		return EmailLinkResult{}, fmt.Errorf("lock link account: %w", err)
	}
	now, err := store.Now(ctx)
	if err != nil {
		return EmailLinkResult{}, fmt.Errorf("sample link time: %w", err)
	}
	if !now.Before(challenge.ExpiresAt) {
		return EmailLinkResult{Decision: Decision{Rejection: RejectedVerification}}, nil
	}
	if !liveSession(session, now) {
		return EmailLinkResult{Decision: Decision{Rejection: RejectedSession}}, nil
	}
	identity, err := store.EmailIdentity(ctx, challenge.Email)
	if err != nil {
		return EmailLinkResult{}, fmt.Errorf("read link identity: %w", err)
	}
	if identity != nil {
		if err := validateIdentity(*identity, challenge.Email, ""); err != nil {
			return EmailLinkResult{}, err
		}
		if identity.AccountID != session.AccountID {
			return EmailLinkResult{Decision: Decision{Rejection: RejectedIdentityConflict}}, nil
		}
		return EmailLinkResult{AccountID: session.AccountID, Email: challenge.Email, AlreadyLinked: true}, nil
	}
	existing, err := store.AccountEmailIdentity(ctx, session.AccountID)
	if err != nil {
		return EmailLinkResult{}, fmt.Errorf("read account email slot: %w", err)
	}
	if existing != nil {
		if err := validateIdentity(*existing, "", session.AccountID); err != nil {
			return EmailLinkResult{}, err
		}
		return EmailLinkResult{Decision: Decision{Rejection: RejectedIdentityConflict}}, nil
	}
	id, err := s.nextID()
	if err != nil {
		return EmailLinkResult{}, err
	}
	if err := store.InsertEmailIdentity(ctx, EmailIdentity{ID: id, AccountID: session.AccountID, Email: challenge.Email, CreatedAt: now}); err != nil {
		return EmailLinkResult{}, fmt.Errorf("insert linked email identity: %w", err)
	}
	return EmailLinkResult{AccountID: session.AccountID, Email: challenge.Email}, nil
}

func validateIdentity(identity EmailIdentity, email, accountID string) error {
	normalized, err := normalizeEmail(identity.Email)
	if err != nil || normalized != identity.Email || identity.ID == "" || identity.AccountID == "" || (email != "" && email != identity.Email) || (accountID != "" && accountID != identity.AccountID) {
		return fmt.Errorf("stored email identity: %w", ErrInvalidState)
	}
	return nil
}
