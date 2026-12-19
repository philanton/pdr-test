package trainer

import (
	"context"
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

// PracticeSnapshot maps the documented submitted attempt plus learn_items
// ownership link. Feedback is reconstructed from the immutable question.
type PracticeSnapshot struct {
	ID         string
	AccountID  string
	QuestionID string
	Answer     Answer
}

type SubmitPracticeAnswerCommand struct {
	AccountID string
	PracticeSubmission
}

type PracticeAnswerResult struct {
	ID              string
	Replay          bool
	Feedback        Feedback
	LatestResult    LatestResult
	TopicProgress   Progress
	OverallProgress Progress
}

type PracticeStore interface {
	ProgressStore
	// LockPractice serializes an ID even if it does not yet exist, so concurrent
	// retries cannot both insert. A nil snapshot means a genuinely unused ID.
	// Look up globally and return ErrNotFound for an inaccessible ID, including
	// an ID already reserved by an exam slot. Check ownership using account ID.
	LockPractice(context.Context, string, string) (*PracticeSnapshot, error)
	QuestionVersion(context.Context, string) (QuestionData, error)
	Now(context.Context) (time.Time, error)
	InsertPractice(context.Context, PracticeSnapshot) error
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

// SubmitPracticeAnswer owns retry detection, evaluation, the append-only write,
// and current progress. V1 assumes one live bank; edition switching and account
// edition preferences belong to the future release that introduces a second.
func (s Service) SubmitPracticeAnswer(ctx context.Context, store PracticeStore, cmd SubmitPracticeAnswerCommand) (PracticeAnswerResult, error) {
	if cmd.AccountID == "" || cmd.ID == "" || cmd.QuestionID == "" {
		return PracticeAnswerResult{}, fmt.Errorf("practice: supply account, attempt, and question IDs: %w", ErrInvalid)
	}
	saved, err := store.LockPractice(ctx, cmd.AccountID, cmd.ID)
	if err != nil {
		return PracticeAnswerResult{}, fmt.Errorf("lock practice submission: %w", err)
	}
	if saved != nil {
		if saved.ID != cmd.ID || saved.AccountID != cmd.AccountID {
			return PracticeAnswerResult{}, ErrNotFound
		}
		if saved.QuestionID != cmd.QuestionID || saved.Answer.AnswerPosition != cmd.AnswerPosition || saved.Answer.Unsure != cmd.Unsure {
			return PracticeAnswerResult{}, fmt.Errorf("practice attempt: use a new ID for a changed submission: %w", ErrConflict)
		}
	}
	catalog, err := store.ActiveCatalog(ctx)
	if err != nil {
		return PracticeAnswerResult{}, fmt.Errorf("load practice catalog: %w", err)
	}
	if err := validateCatalogData(catalog); err != nil {
		return PracticeAnswerResult{}, err
	}
	var question QuestionData
	var existing *PracticeAttempt
	if saved != nil {
		question, err = store.QuestionVersion(ctx, saved.QuestionID)
		if err != nil {
			return PracticeAnswerResult{}, fmt.Errorf("load submitted question version: %w", err)
		}
		if question.Question.ID != saved.QuestionID {
			return PracticeAnswerResult{}, fmt.Errorf("stored practice question mismatch: %w", ErrInvalidState)
		}
		if err := validateQuestionData(question); err != nil {
			return PracticeAnswerResult{}, fmt.Errorf("stored practice question: %w: %v", ErrInvalidState, err)
		}
		feedback, err := evaluate(question.Question, saved.Answer.AnswerPosition, saved.Answer.Unsure, saved.Answer.SubmittedAt)
		if err != nil {
			return PracticeAnswerResult{}, fmt.Errorf("stored practice answer: %w: %v", ErrInvalidState, err)
		}
		existing = &PracticeAttempt{AccountID: saved.AccountID, Attempt: Attempt{ID: saved.ID, QuestionID: saved.QuestionID, Feedback: feedback}}
	} else {
		found := false
		for _, q := range catalog.Questions {
			if q.Question.ID == cmd.QuestionID {
				question, found = q, true
				break
			}
		}
		if !found {
			return PracticeAnswerResult{}, ErrNotFound
		}
	}
	var attempt PracticeAttempt
	var replay bool
	if existing != nil {
		attempt, replay, err = SubmitPractice(cmd.AccountID, question.Question, cmd.PracticeSubmission, existing, saved.Answer.SubmittedAt)
	} else {
		now, clockErr := store.Now(ctx)
		if clockErr != nil {
			return PracticeAnswerResult{}, fmt.Errorf("sample practice time after lock: %w", clockErr)
		}
		attempt, replay, err = SubmitPractice(cmd.AccountID, question.Question, cmd.PracticeSubmission, nil, now)
	}
	if err != nil {
		return PracticeAnswerResult{}, err
	}
	if !replay {
		if err := store.InsertPractice(ctx, PracticeSnapshot{ID: attempt.Attempt.ID, AccountID: attempt.AccountID, QuestionID: attempt.Attempt.QuestionID, Answer: answerFrom(attempt.Attempt.Feedback)}); err != nil {
			return PracticeAnswerResult{}, fmt.Errorf("insert practice attempt and owner link: %w", err)
		}
	}
	history, err := store.SubmittedAnswers(ctx, cmd.AccountID, catalog.BankVersionID, "")
	if err != nil {
		return PracticeAnswerResult{}, fmt.Errorf("load current practice progress: %w", err)
	}
	overall, err := storedProgress(catalogRules(catalog), history)
	if err != nil {
		return PracticeAnswerResult{}, err
	}
	topic, err := TopicProgress(question.Question.TopicID, catalogRules(catalog), history)
	if err != nil {
		return PracticeAnswerResult{}, fmt.Errorf("stored topic progress: %w: %v", ErrInvalidState, err)
	}
	latest, err := storedProgress([]Question{question.Question}, history)
	if err != nil {
		return PracticeAnswerResult{}, err
	}
	return PracticeAnswerResult{ID: attempt.Attempt.ID, Replay: replay, Feedback: attempt.Attempt.Feedback,
		LatestResult: latest.Questions[0].LatestResult, TopicProgress: topic.Progress, OverallProgress: overall.Progress}, nil
}
