package app

import (
	"context"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type SessionKind string

const (
	SignedOut SessionKind = "signed_out"
	Guest     SessionKind = "guest"
	Account   SessionKind = "account"
)

// Session is safe for transport; ownership and credential material stay private.
type Session struct {
	Kind            SessionKind
	ActiveExamID    string
	LastEndedExamID string
}

// SessionResult keeps the cookie credential separate from the public view.
// A nonempty credential is returned only after successful commit.
type SessionResult struct {
	Session             Session
	Credential          string
	CredentialExpiresAt time.Time
}

func (s *Service) GetSession(ctx context.Context, credential string) (Session, error) {
	result := Session{Kind: SignedOut}
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		resolved, err := s.auth.ResolveSession(ctx, tx, auth.SessionCommand{Credential: credential})
		if err != nil || resolved.Rejection != "" {
			return err
		}
		result, err = s.session(ctx, tx, resolved.Session)
		return err
	})
	if err != nil {
		return Session{}, err
	}
	return result, nil
}

func (s *Service) session(ctx context.Context, tx TxStore, view auth.SessionView) (Session, error) {
	kind := Guest
	owner := trainer.Owner{GuestSessionID: view.ID}
	if view.AccountID != "" {
		kind = Account
		owner = trainer.Owner{AccountID: view.AccountID}
	}
	status, err := s.trainer.ExamStatus(ctx, tx, owner)
	if err != nil {
		return Session{}, err
	}
	result := Session{Kind: kind}
	if status.ActiveExam != nil {
		result.ActiveExamID = status.ActiveExam.ID
	}
	if status.LastEndedExam != nil {
		result.LastEndedExamID = status.LastEndedExam.ID
	}
	return result, nil
}

func (s *Service) Logout(ctx context.Context, credential string) error {
	return s.store.WithinTx(ctx, func(tx TxStore) error {
		return s.auth.RevokeSession(ctx, tx, auth.SessionCommand{Credential: credential})
	})
}
