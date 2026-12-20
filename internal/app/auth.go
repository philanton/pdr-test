package app

import (
	"context"
	"fmt"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

// IssueEmailCode gates ordinary sign-in and commits issuance before delivery.
// An error from the sender does not undo issuance or refund its budget. In that
// case the safe issuance result is retained so callers can respect the cooldown.
func (s *Service) IssueEmailCode(ctx context.Context, cmd auth.IssueEmailCodeCommand) (auth.IssueEmailCodeResult, error) {
	var result auth.IssueEmailCodeResult
	var delivery auth.Delivery
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		if cmd.Intent == auth.LinkEmail {
			if _, err := s.owner(ctx, tx, cmd.SessionCredential, true); err != nil {
				return err
			}
		}
		if cmd.Intent == auth.SignIn {
			resolved, err := s.auth.ResolveSession(ctx, tx, auth.SessionCommand{Credential: cmd.SessionCredential})
			if err != nil {
				return err
			}
			if resolved.Rejection == "" && resolved.Session.AccountID == "" {
				status, err := s.trainer.ExamStatus(ctx, tx, trainer.Owner{GuestSessionID: resolved.Session.ID})
				if err != nil {
					return err
				}
				if status.ActiveExam != nil {
					return ErrActiveGuestExam
				}
			}
		}
		var err error
		result, delivery, err = s.auth.IssueEmailCode(ctx, tx, cmd)
		return err
	})
	if err != nil {
		return auth.IssueEmailCodeResult{}, err
	}
	if result.Rejection == "" {
		if err := s.sender.Send(ctx, delivery); err != nil {
			return result, fmt.Errorf("deliver committed email challenge: %w", err)
		}
	}
	return result, nil
}

type EmailSignInResult struct {
	auth.Decision
	SessionResult
}

func (s *Service) CompleteEmailSignIn(ctx context.Context, cmd auth.CompleteEmailCommand) (EmailSignInResult, error) {
	var result EmailSignInResult
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		completed, err := s.auth.CompleteEmailSignIn(ctx, tx, cmd)
		if err != nil {
			return err
		}
		result.Decision = completed.Decision
		if completed.Rejection != "" {
			// Expected rejection can include failed-guess or consumption writes.
			return nil
		}
		if completed.ProvenGuestSessionID != "" {
			newAccountID := ""
			if completed.AccountCreated {
				newAccountID = completed.Session.AccountID
			}
			if err := s.trainer.FinishGuestSignIn(ctx, tx, completed.ProvenGuestSessionID, newAccountID); err != nil {
				return err // Rolls back proof consumption, account and rotation too.
			}
		}
		result.Session, err = s.session(ctx, tx, completed.Session)
		if err != nil {
			return err
		}
		result.Credential = completed.Credential
		result.CredentialExpiresAt = completed.Session.ExpiresAt
		return nil
	})
	if err != nil {
		return EmailSignInResult{}, err
	}
	return result, nil
}

type EmailLinkResult struct {
	auth.Decision
	Identities []auth.IdentityView
}

func (s *Service) CompleteEmailLink(ctx context.Context, cmd auth.CompleteEmailCommand) (EmailLinkResult, error) {
	var result EmailLinkResult
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		if _, err := s.owner(ctx, tx, cmd.SessionCredential, true); err != nil {
			return err
		}
		completed, err := s.auth.CompleteEmailLink(ctx, tx, cmd)
		if err != nil {
			return err
		}
		result.Decision = completed.Decision
		if completed.Rejection != "" {
			return nil
		}
		result.Identities, err = s.auth.Identities(ctx, tx, completed.AccountID)
		return err
	})
	if err != nil {
		return EmailLinkResult{}, err
	}
	return result, nil
}

func (s *Service) Identities(ctx context.Context, credential string) ([]auth.IdentityView, error) {
	var result []auth.IdentityView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, true)
		if err != nil {
			return err
		}
		result, err = s.auth.Identities(ctx, tx, owner.AccountID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
