package app

import (
	"context"
	"errors"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type StartExamResult struct {
	trainer.StartExamResult
	Credential          string // New guest cookie, only after commit.
	CredentialExpiresAt time.Time
}

func (s *Service) StartExam(ctx context.Context, credential string) (StartExamResult, error) {
	var result StartExamResult
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		resolved, err := s.auth.ResolveSession(ctx, tx, auth.SessionCommand{Credential: credential})
		if err != nil {
			return err
		}
		if resolved.Rejection != "" {
			resolved, err = s.auth.CreateGuestSession(ctx, tx, auth.CreateGuestSessionCommand{})
			if err != nil {
				return err
			}
			result.Credential = resolved.Credential
			result.CredentialExpiresAt = resolved.Session.ExpiresAt
		}
		owner := trainer.Owner{GuestSessionID: resolved.Session.ID}
		if resolved.Session.AccountID != "" {
			owner = trainer.Owner{AccountID: resolved.Session.AccountID}
		}
		result.StartExamResult, err = s.trainer.StartExam(ctx, tx, owner)
		return err
	})
	if err != nil {
		return StartExamResult{}, err
	}
	return result, nil
}

func (s *Service) GetExam(ctx context.Context, credential, examID string) (trainer.ExamView, error) {
	var result trainer.ExamView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, false)
		if err != nil {
			return err
		}
		result, err = s.trainer.GetExam(ctx, tx, trainer.ExamCommand{Owner: owner, ExamID: examID})
		return err
	})
	if err != nil {
		return trainer.ExamView{}, err
	}
	return result, nil
}

// ExamAnswer accepts no browser-selected owner or submission time.
type ExamAnswer struct {
	ExamID         string
	AttemptID      string
	AnswerPosition int
	Unsure         bool
}

func (s *Service) SubmitExamAnswer(ctx context.Context, credential string, answer ExamAnswer) (trainer.ExamAnswerResult, error) {
	var result trainer.ExamAnswerResult
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, false)
		if err != nil {
			return err
		}
		result, err = s.trainer.SubmitExamAnswer(ctx, tx, trainer.SubmitExamAnswerCommand{
			ExamCommand: trainer.ExamCommand{Owner: owner, ExamID: answer.ExamID},
			AttemptID:   answer.AttemptID, AnswerPosition: answer.AnswerPosition, Unsure: answer.Unsure,
		})
		return err
	})
	if err != nil {
		return trainer.ExamAnswerResult{}, err
	}
	return result, nil
}

func (s *Service) AbandonExam(ctx context.Context, credential, examID string) (trainer.ExamView, error) {
	var result trainer.ExamView
	var conflict *trainer.ExamConflict
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, false)
		if err != nil {
			return err
		}
		cmd := trainer.ExamCommand{Owner: owner, ExamID: examID}
		result, err = s.trainer.AbandonExam(ctx, tx, cmd)
		if errors.As(err, &conflict) && conflict.Exam.EndReason == trainer.EndExpired {
			// Trainer rejected abandonment at the deadline. Materialize its
			// effective result through trainer, then commit before exposing the
			// expected conflict. Storage errors still roll back everything.
			_, err = s.trainer.GetExam(ctx, tx, cmd)
		}
		return err
	})
	if err != nil {
		return trainer.ExamView{}, err
	}
	if conflict != nil {
		return trainer.ExamView{}, conflict
	}
	return result, nil
}

func (s *Service) ReviewExam(ctx context.Context, credential, examID string) (trainer.ReviewView, error) {
	var result trainer.ReviewView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, false)
		if err != nil {
			return err
		}
		result, err = s.trainer.ReviewExam(ctx, tx, trainer.ExamCommand{Owner: owner, ExamID: examID})
		return err
	})
	if err != nil {
		return trainer.ReviewView{}, err
	}
	return result, nil
}

// ExpireExams runs one bounded batch for a worker. Scheduling and real row
// claiming/locking are responsibilities of runtime and PostgreSQL respectively.
func (s *Service) ExpireExams(ctx context.Context, limit int) (int, error) {
	var count int
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		var err error
		count, err = s.trainer.ExpireExams(ctx, tx, limit)
		return err
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
