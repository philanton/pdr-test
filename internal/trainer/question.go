// Package trainer implements pure domain rules and storage-backed trainer use
// cases. Service owns loading, locking, state restoration and persistence through
// caller-supplied transaction-bound stores. Callers own transaction boundaries
// and authenticated identity. Storage-boundary types contain solutions; service
// results expose solutions only in successful feedback for submitted answers.
package trainer

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type QuestionStore interface {
	QuestionVersion(context.Context, string) (QuestionData, error)
}

// Question reads immutable content without a transaction or solution disclosure.
func (s Service) Question(ctx context.Context, store QuestionStore, questionID string) (QuestionView, error) {
	if questionID == "" {
		return QuestionView{}, fmt.Errorf("question ID: must be supplied: %w", ErrInvalid)
	}
	question, err := store.QuestionVersion(ctx, questionID)
	if err != nil {
		return QuestionView{}, fmt.Errorf("read question: %w", err)
	}
	if question.Question.ID != questionID {
		return QuestionView{}, fmt.Errorf("stored question mismatch: %w", ErrInvalidState)
	}
	if err := validateQuestionData(question); err != nil {
		return QuestionView{}, fmt.Errorf("stored question: %w: %v", ErrInvalidState, err)
	}
	return questionView(question), nil
}

var (
	ErrInvalid  = errors.New("invalid trainer input")
	ErrConflict = errors.New("trainer state conflict")
	ErrNotFound = errors.New("trainer item not found")
)

var ErrInvalidState = errors.New("invalid stored trainer state")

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

// Answer contains the three persisted submission fields. A nil *Answer denotes
// an unanswered slot; partial nullable SQL tuples must be rejected by adapters.
type Answer struct {
	AnswerPosition int
	Unsure         bool
	SubmittedAt    time.Time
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

type AnswerOption struct {
	Position int
	Text     string
}

// QuestionImage contains versioned application asset identities, not object
// storage keys or provider URLs. Transport owns the eventual app URL mapping.
type QuestionImage struct {
	ID       string
	Position int
	Alt      *string
}

// QuestionContent is safe for an unanswered question or a practice revisit.
type QuestionContent struct {
	Prompt  string
	Options []AnswerOption
	Images  []QuestionImage
}

// QuestionData is the trainer's immutable catalog value at the storage
// boundary. It includes a solution. Return QuestionView to callers instead.
type QuestionData struct {
	Question Question
	Content  QuestionContent
}

// QuestionView omits solutions. Only successful feedback may reveal one.
type QuestionView struct {
	ID       string
	Position int
	Content  QuestionContent
}

type Topic struct {
	ID             string
	Title          string
	Number         int
	SubtopicNumber *int
}

type Catalog struct {
	BankVersionID string
	Topics        []Topic
	Questions     []QuestionData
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

func validateQuestionData(q QuestionData) error {
	if err := q.Question.validate(); err != nil {
		return err
	}
	if q.Content.Prompt == "" || len(q.Content.Options) != q.Question.OptionCount {
		return fmt.Errorf("question %s: supply prompt and all ordered options", q.Question.ID)
	}
	for i, option := range q.Content.Options {
		if option.Position != i+1 || option.Text == "" {
			return fmt.Errorf("question %s: options need consecutive positions and text", q.Question.ID)
		}
	}
	for i, image := range q.Content.Images {
		if image.ID == "" || image.Position != i+1 {
			return fmt.Errorf("question %s: images need IDs and consecutive positions", q.Question.ID)
		}
	}
	return nil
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

func validateCatalogData(c Catalog) error {
	if c.BankVersionID == "" {
		return fmt.Errorf("catalog: missing bank version: %w", ErrInvalidState)
	}
	topics := make(map[string]bool, len(c.Topics))
	for _, topic := range c.Topics {
		if topic.ID == "" || topics[topic.ID] || topic.Number < 1 || (topic.SubtopicNumber != nil && *topic.SubtopicNumber < 1) {
			return fmt.Errorf("catalog: invalid topic identity/order: %w", ErrInvalidState)
		}
		topics[topic.ID] = true
	}
	questions := make([]Question, len(c.Questions))
	positions := make(map[string]map[int]bool)
	for i, q := range c.Questions {
		if err := validateQuestionData(q); err != nil {
			return fmt.Errorf("catalog: %w: %v", ErrInvalidState, err)
		}
		if q.Question.BankVersionID != c.BankVersionID || !topics[q.Question.TopicID] {
			return fmt.Errorf("catalog: question outside bank/topic: %w", ErrInvalidState)
		}
		if positions[q.Question.TopicID] == nil {
			positions[q.Question.TopicID] = make(map[int]bool)
		}
		if positions[q.Question.TopicID][q.Question.Position] {
			return fmt.Errorf("catalog: duplicate question position: %w", ErrInvalidState)
		}
		positions[q.Question.TopicID][q.Question.Position] = true
		questions[i] = q.Question
	}
	if err := validateCatalog(questions); err != nil {
		return fmt.Errorf("catalog: %w: %v", ErrInvalidState, err)
	}
	return nil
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

func answerFrom(feedback Feedback) Answer {
	return Answer{AnswerPosition: feedback.AnswerPosition, Unsure: feedback.Unsure, SubmittedAt: feedback.SubmittedAt}
}

func questionView(q QuestionData) QuestionView {
	content := q.Content
	content.Options = append([]AnswerOption(nil), content.Options...)
	content.Images = append([]QuestionImage(nil), content.Images...)
	for i := range content.Images {
		if content.Images[i].Alt != nil {
			alt := *content.Images[i].Alt
			content.Images[i].Alt = &alt
		}
	}
	return QuestionView{ID: q.Question.ID, Position: q.Question.Position, Content: content}
}

func catalogRules(catalog Catalog) []Question {
	questions := make([]Question, len(catalog.Questions))
	for i, q := range catalog.Questions {
		questions[i] = q.Question
	}
	return questions
}

func hasTopic(catalog Catalog, id string) bool {
	for _, topic := range catalog.Topics {
		if topic.ID == id {
			return true
		}
	}
	return false
}

func comparePosition(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
