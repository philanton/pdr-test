package auth

import (
	"context"
	"fmt"
	"time"
)

// Session is internal storage data. Empty AccountID denotes a guest.
type Session struct {
	ID               string
	AccountID        string
	CredentialDigest Digest
	CreatedAt        time.Time
	ExpiresAt        time.Time
	RevokedAt        time.Time // Zero until revoked. Retain the row and guest history.
}

// SessionView has no credential material. App derives trainer ownership from it.
type SessionView struct {
	ID        string
	AccountID string
	ExpiresAt time.Time
}

type SessionResult struct {
	Decision
	Session    SessionView
	Credential string // Only the cookie writer receives this, after commit.
}

type SessionCommand struct{ Credential string }

// CreateGuestSessionCommand carries no browser-selected ownership or lifetime.
// App calls this only when a guest session is needed for a new operation.
type CreateGuestSessionCommand struct{}

type SessionStore interface {
	// LockSession looks up by digest, returns nil when missing, and serializes
	// resolution, logout, linking and guest rotation until the transaction ends.
	LockSession(context.Context, Digest) (*Session, error)
	// Now must sample fresh authoritative time after locks, not transaction start.
	Now(context.Context) (time.Time, error)
}

type SessionCreateStore interface {
	Now(context.Context) (time.Time, error)
	InsertSession(context.Context, Session) error
}

type SessionRevokeStore interface {
	SessionStore
	RevokeSession(context.Context, string, time.Time) error
}

func sessionView(session Session) SessionView {
	return SessionView{ID: session.ID, AccountID: session.AccountID, ExpiresAt: session.ExpiresAt}
}

func liveSession(session *Session, now time.Time) bool {
	return session != nil && session.RevokedAt.IsZero() && !now.Before(session.CreatedAt) && now.Before(session.ExpiresAt)
}

func loadSession(ctx context.Context, store SessionStore, credential string) (*Session, error) {
	if credential == "" {
		return nil, nil
	}
	session, err := store.LockSession(ctx, digest(credential))
	if err != nil {
		return nil, fmt.Errorf("lock session: %w", err)
	}
	if session != nil && (session.ID == "" || session.CredentialDigest != digest(credential) || !session.ExpiresAt.After(session.CreatedAt)) {
		return nil, fmt.Errorf("stored session: %w", ErrInvalidState)
	}
	return session, nil
}

func (s Service) makeSession(accountID string, now time.Time, lifetime time.Duration) (Session, string, error) {
	id, err := s.nextID()
	if err != nil {
		return Session{}, "", err
	}
	credential, err := newCredential()
	if err != nil {
		return Session{}, "", err
	}
	return Session{ID: id, AccountID: accountID, CredentialDigest: digest(credential), CreatedAt: now, ExpiresAt: now.Add(lifetime)}, credential, nil
}

// CreateGuestSession issues a fresh seven-day guest credential. The row and its
// history survive expiry; only access through the credential ends. App publishes
// the credential to the cookie writer only after the transaction commits.
func (s Service) CreateGuestSession(ctx context.Context, store SessionCreateStore, _ CreateGuestSessionCommand) (SessionResult, error) {
	now, err := store.Now(ctx)
	if err != nil {
		return SessionResult{}, fmt.Errorf("sample guest session time: %w", err)
	}
	session, credential, err := s.makeSession("", now, GuestSessionLifetime)
	if err != nil {
		return SessionResult{}, err
	}
	if err := store.InsertSession(ctx, session); err != nil {
		return SessionResult{}, fmt.Errorf("insert guest session: %w", err)
	}
	return SessionResult{Session: sessionView(session), Credential: credential}, nil
}

func (s Service) ResolveSession(ctx context.Context, store SessionStore, cmd SessionCommand) (SessionResult, error) {
	session, err := loadSession(ctx, store, cmd.Credential)
	if err != nil {
		return SessionResult{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return SessionResult{}, fmt.Errorf("sample session time: %w", err)
	}
	if !liveSession(session, now) {
		return SessionResult{Decision: Decision{Rejection: RejectedSession}}, nil
	}
	return SessionResult{Session: sessionView(*session)}, nil
}

// RevokeSession is idempotent, including absent, expired and revoked credentials.
func (s Service) RevokeSession(ctx context.Context, store SessionRevokeStore, cmd SessionCommand) error {
	session, err := loadSession(ctx, store, cmd.Credential)
	if err != nil {
		return err
	}
	if session == nil || !session.RevokedAt.IsZero() {
		return nil
	}
	now, err := store.Now(ctx)
	if err != nil {
		return fmt.Errorf("sample revocation time: %w", err)
	}
	if err := store.RevokeSession(ctx, session.ID, now); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}
