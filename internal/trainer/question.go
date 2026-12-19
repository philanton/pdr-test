// Package trainer implements pure domain rules and storage-backed trainer use
// cases. Service owns loading, locking, state restoration and persistence through
// caller-supplied transaction-bound stores. Callers own transaction boundaries
// and authenticated identity. Storage-boundary types contain solutions; service
// results expose solutions only in successful feedback for submitted answers.
package trainer

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalid  = errors.New("invalid trainer input")
	ErrConflict = errors.New("trainer state conflict")
	ErrNotFound = errors.New("trainer item not found")
)

// Question identifies an immutable question version. Positions are one-based;
// option positions are contiguous, from 1 through OptionCount.
type Question struct {
	ID                    string
	BankVersionID         string
	TopicID               string
	Position              int
	OptionCount           int
	CorrectAnswerPosition int
}

func (q Question) validate() error {
	if q.ID == "" || q.BankVersionID == "" || q.TopicID == "" {
		return fmt.Errorf("question: supply question, bank version, and topic IDs: %w", ErrInvalid)
	}
	if q.Position < 1 {
		return fmt.Errorf("question %s position: must be one-based: %w", q.ID, ErrInvalid)
	}
	if q.OptionCount < 2 || q.OptionCount > 5 {
		return fmt.Errorf("question %s option count: must be 2–5: %w", q.ID, ErrInvalid)
	}
	if q.CorrectAnswerPosition < 1 || q.CorrectAnswerPosition > q.OptionCount {
		return fmt.Errorf("question %s correct answer: must reference an option: %w", q.ID, ErrInvalid)
	}
	return nil
}

// SelectQuestions selects an ordered ticket without replacement. Supply a
// uniform random intN for production or a deterministic function for tests.
// intN must return a value in [0, n); the input catalog is never changed.
func SelectQuestions(catalog []Question, intN func(n int) int) ([]Question, error) {
	if len(catalog) < ExamQuestionCount || intN == nil {
		return nil, fmt.Errorf("selection: supply at least 20 questions and intN: %w", ErrInvalid)
	}
	if err := validateCatalog(catalog); err != nil {
		return nil, err
	}
	questions := append([]Question(nil), catalog...)
	for i := 0; i < ExamQuestionCount; i++ {
		n := len(questions) - i
		j := intN(n)
		if j < 0 || j >= n {
			return nil, fmt.Errorf("intN(%d): must return a value in [0, %d): %w", n, n, ErrInvalid)
		}
		questions[i], questions[i+j] = questions[i+j], questions[i]
	}
	return questions[:ExamQuestionCount:ExamQuestionCount], nil
}

func validateCatalog(catalog []Question) error {
	seen := make(map[string]bool, len(catalog))
	for _, q := range catalog {
		if err := q.validate(); err != nil {
			return err
		}
		if seen[q.ID] {
			return fmt.Errorf("question %s: supply distinct question versions: %w", q.ID, ErrInvalid)
		}
		if q.BankVersionID != catalog[0].BankVersionID {
			return fmt.Errorf("catalog: use one bank version: %w", ErrInvalid)
		}
		seen[q.ID] = true
	}
	return nil
}

// Feedback is available only after a successful submission.
type Feedback struct {
	AnswerPosition        int
	CorrectAnswerPosition int
	Correct               bool
	Unsure                bool
	SubmittedAt           time.Time
}

// Attempt is a submitted answer, never a draft or an unanswered exam slot.
type Attempt struct {
	ID         string
	QuestionID string
	Feedback   Feedback
}

func evaluate(q Question, answerPosition int, unsure bool, now time.Time) (Feedback, error) {
	if answerPosition < 1 || answerPosition > q.OptionCount {
		return Feedback{}, fmt.Errorf("answer position: must be between 1 and %d: %w", q.OptionCount, ErrInvalid)
	}
	if now.IsZero() {
		return Feedback{}, fmt.Errorf("submitted at: supply an explicit time: %w", ErrInvalid)
	}
	return Feedback{
		AnswerPosition: answerPosition, CorrectAnswerPosition: q.CorrectAnswerPosition,
		Correct: answerPosition == q.CorrectAnswerPosition, Unsure: unsure, SubmittedAt: now,
	}, nil
}
