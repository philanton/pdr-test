package trainer

import (
	"fmt"
	"time"
)

type PracticeSubmission struct {
	ID             string
	QuestionID     string
	AnswerPosition int
	Unsure         bool
}

type PracticeAttempt struct {
	AccountID string
	Attempt   Attempt
}

// SubmitPractice evaluates a new submission, or checks a stored attempt with
// the requested ID. replay tells the caller not to append another history row.
// The caller must look up IDs globally to distinguish an inaccessible ID from
// a new one and serialize inserts. No history or progress is mutated here.
// On replay, recompute progress from current owner-scoped history separately;
// feedback still belongs to the original submission.
func SubmitPractice(accountID string, question Question, submission PracticeSubmission, existing *PracticeAttempt, now time.Time) (attempt PracticeAttempt, replay bool, err error) {
	if accountID == "" || submission.ID == "" || submission.QuestionID == "" {
		return PracticeAttempt{}, false, fmt.Errorf("practice: supply account, attempt, and question IDs: %w", ErrInvalid)
	}
	if existing != nil {
		if existing.Attempt.ID != submission.ID {
			return PracticeAttempt{}, false, fmt.Errorf("existing attempt: must match the requested ID: %w", ErrInvalid)
		}
		if existing.AccountID != accountID {
			return PracticeAttempt{}, false, ErrNotFound
		}
		feedback := existing.Attempt.Feedback
		if existing.Attempt.QuestionID != submission.QuestionID || feedback.AnswerPosition != submission.AnswerPosition || feedback.Unsure != submission.Unsure {
			return PracticeAttempt{}, false, fmt.Errorf("practice attempt: use a new ID for a changed submission: %w", ErrConflict)
		}
		return *existing, true, nil
	}
	if err := question.validate(); err != nil {
		return PracticeAttempt{}, false, err
	}
	if question.ID != submission.QuestionID {
		return PracticeAttempt{}, false, fmt.Errorf("question: must match the submission's question version: %w", ErrInvalid)
	}
	feedback, err := evaluate(question, submission.AnswerPosition, submission.Unsure, now)
	if err != nil {
		return PracticeAttempt{}, false, err
	}
	return PracticeAttempt{AccountID: accountID, Attempt: Attempt{
		ID: submission.ID, QuestionID: question.ID, Feedback: feedback,
	}}, false, nil
}
