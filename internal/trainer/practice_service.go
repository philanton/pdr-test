package trainer

import (
	"context"
	"fmt"
)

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
