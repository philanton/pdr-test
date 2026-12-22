// Package app coordinates authenticated use cases and their atomic boundaries.
package app

import (
	"context"
	"errors"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

var (
	ErrUnauthenticated = errors.New("a live account session is required")
	ErrActiveGuestExam = errors.New("finish the guest exam before signing in")
)

// Store is the one application storage dependency. Independent question reads
// use the pool; atomic operations receive one TxStore from WithinTx.
type Store interface {
	trainer.QuestionStore
	// WithinTx owns begin, commit and rollback. A callback error rolls back;
	// nil commits. Return commit failures too. Never retry the callback: it can
	// generate credentials, tickets and challenge codes. Do not retain TxStore.
	WithinTx(context.Context, func(TxStore) error) error
}

// TxStore contains all operations needed within a single application transaction.
// Domain services still consume only their own narrow storage interfaces.
// No participating operation may use a pool connection instead of this handle.
type TxStore interface {
	auth.CodeIssueStore
	auth.EmailSignInStore
	auth.EmailLinkStore
	auth.SessionCreateStore
	auth.SessionRevokeStore
	auth.IdentityStore
	trainer.ExamStore
	trainer.ExamStartStore
	trainer.ExamStatusStore
	trainer.PracticeStore
	trainer.GuestImportStore
	trainer.ExpiryStore
	trainer.ImageStore
}

type Service struct {
	store   Store
	auth    auth.Service
	trainer trainer.Service
	sender  auth.Sender
}

// New accepts one storage dependency. Startup constructs auth with its shared
// code key and supplies the configured sender. There is no database or runtime
// configuration in app.
func New(store Store, authentication auth.Service, sender auth.Sender) *Service {
	return &Service{store: store, auth: authentication, trainer: trainer.NewService(), sender: sender}
}

// Question is an independent immutable read, with no explicit transaction.
func (s *Service) Question(ctx context.Context, questionID string) (trainer.QuestionView, error) {
	return s.trainer.Question(ctx, s.store, questionID)
}

func (s *Service) owner(ctx context.Context, tx TxStore, credential string, accountOnly bool) (trainer.Owner, error) {
	resolved, err := s.auth.ResolveSession(ctx, tx, auth.SessionCommand{Credential: credential})
	if err != nil {
		return trainer.Owner{}, err
	}
	if resolved.Rejection != "" {
		if accountOnly {
			return trainer.Owner{}, ErrUnauthenticated
		}
		return trainer.Owner{}, trainer.ErrNotFound
	}
	if resolved.Session.AccountID != "" {
		return trainer.Owner{AccountID: resolved.Session.AccountID}, nil
	}
	if accountOnly {
		return trainer.Owner{}, ErrUnauthenticated
	}
	return trainer.Owner{GuestSessionID: resolved.Session.ID}, nil
}
