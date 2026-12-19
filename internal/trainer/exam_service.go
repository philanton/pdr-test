package trainer

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Service owns trainer use cases. Each store argument MUST be bound to the
// caller's transaction. The application begins/commits/rolls back that
// transaction, including rolling back on any error, and composes other domains
// there. Trainer never begins or commits transactions. Results become accepted
// responses only after the caller successfully commits.
//
// NewID and IntN are required only for starting a new exam. Startup supplies an
// ID generator and uniform randomness; tests supply deterministic functions.
type Service struct {
	NewID func() string
	IntN  func(int) int
}

// QuestionView omits solutions. Only successful feedback may reveal one.
type QuestionView struct {
	ID       string
	Position int
	Content  QuestionContent
}

type ExamSlotView struct {
	AttemptID string
	Position  int
	Question  QuestionView
	Feedback  *Feedback
}

type ExamView struct {
	Summary ExamSummary
	Slots   []ExamSlotView
}

type ExamCommand struct {
	Owner  Owner
	ExamID string
}

type SubmitExamAnswerCommand struct {
	ExamCommand
	AttemptID      string
	AnswerPosition int
	Unsure         bool
}

type ExamAnswerResult struct {
	Feedback Feedback
	Exam     ExamSummary
}

// ExamConflict carries current authoritative state without coupling errors to
// HTTP. A transport may map it to its terminal-conflict response.
type ExamConflict struct {
	Exam  ExamSummary
	Cause error
}

func (e *ExamConflict) Error() string { return e.Cause.Error() }
func (e *ExamConflict) Unwrap() error { return e.Cause }

func (s Service) SubmitExamAnswer(ctx context.Context, store ExamStore, cmd SubmitExamAnswerCommand) (ExamAnswerResult, error) {
	snapshot, exam, now, err := loadExam(ctx, store, cmd.ExamCommand)
	if err != nil {
		return ExamAnswerResult{}, err
	}
	next, feedback, err := exam.Submit(cmd.AttemptID, cmd.AnswerPosition, cmd.Unsure, now)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return ExamAnswerResult{}, &ExamConflict{Exam: exam.Summary(now), Cause: err}
		}
		return ExamAnswerResult{}, err
	}
	if _, replay := exam.attempts[cmd.AttemptID]; !replay {
		change := ExamChange{Answer: &ExamAnswerChange{AttemptID: cmd.AttemptID, Answer: answerFrom(feedback)}}
		change.End = endFrom(next.Summary(now))
		if err := store.SaveExam(ctx, snapshot.ID, change); err != nil {
			return ExamAnswerResult{}, fmt.Errorf("save exam answer: %w", err)
		}
	}
	return ExamAnswerResult{Feedback: feedback, Exam: next.Summary(now)}, nil
}

func (s Service) GetExam(ctx context.Context, store ExamStore, cmd ExamCommand) (ExamView, error) {
	snapshot, exam, now, err := loadExam(ctx, store, cmd)
	if err != nil {
		return ExamView{}, err
	}
	if err := saveEffectiveEnd(ctx, store, snapshot, exam.Summary(now)); err != nil {
		return ExamView{}, err
	}
	return examView(snapshot, exam, now), nil
}

func (s Service) AbandonExam(ctx context.Context, store ExamStore, cmd ExamCommand) (ExamView, error) {
	snapshot, exam, now, err := loadExam(ctx, store, cmd)
	if err != nil {
		return ExamView{}, err
	}
	next, err := exam.Abandon(now)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			return ExamView{}, &ExamConflict{Exam: exam.Summary(now), Cause: err}
		}
		return ExamView{}, err
	}
	if err := saveEffectiveEnd(ctx, store, snapshot, next.Summary(now)); err != nil {
		return ExamView{}, err
	}
	return examView(snapshot, next, now), nil
}

type ReviewView struct {
	ExamID string
	Items  []ReviewAnswer
}

type ReviewAnswer struct {
	Position int
	Question QuestionView
	Feedback Feedback
}

func (s Service) ReviewExam(ctx context.Context, store ExamStore, cmd ExamCommand) (ReviewView, error) {
	snapshot, exam, now, err := loadExam(ctx, store, cmd)
	if err != nil {
		return ReviewView{}, err
	}
	items, err := exam.Review(now)
	if err != nil {
		return ReviewView{}, err
	}
	if err := saveEffectiveEnd(ctx, store, snapshot, exam.Summary(now)); err != nil {
		return ReviewView{}, err
	}
	questions := make(map[string]QuestionData, len(snapshot.Slots))
	for _, slot := range snapshot.Slots {
		questions[slot.Question.Question.ID] = slot.Question
	}
	view := ReviewView{ExamID: snapshot.ID, Items: make([]ReviewAnswer, 0, len(items))}
	for _, item := range items {
		view.Items = append(view.Items, ReviewAnswer{Position: item.Position, Question: questionView(questions[item.Question.ID]), Feedback: item.Attempt.Feedback})
	}
	return view, nil
}

func loadExam(ctx context.Context, store ExamStore, cmd ExamCommand) (ExamSnapshot, Exam, time.Time, error) {
	if err := cmd.Owner.validate(); err != nil {
		return ExamSnapshot{}, Exam{}, time.Time{}, err
	}
	if cmd.ExamID == "" {
		return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("exam ID: must be supplied: %w", ErrInvalid)
	}
	snapshot, err := store.LockExam(ctx, cmd.Owner, cmd.ExamID)
	if err != nil {
		return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("lock owned exam: %w", err)
	}
	if snapshot.ID != cmd.ExamID || snapshot.Owner != cmd.Owner {
		return ExamSnapshot{}, Exam{}, time.Time{}, ErrNotFound
	}
	exam, err := restoreExam(snapshot)
	if err != nil {
		return ExamSnapshot{}, Exam{}, time.Time{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("sample exam time after lock: %w", err)
	}
	if now.IsZero() || now.Before(snapshot.StartedAt) {
		return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("exam clock: must be at or after start: %w", ErrInvalidState)
	}
	if snapshot.End != nil && now.Before(snapshot.End.EndedAt) {
		return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("exam clock precedes saved end: %w", ErrInvalidState)
	}
	for _, attempt := range exam.attempts {
		if now.Before(attempt.Feedback.SubmittedAt) {
			return ExamSnapshot{}, Exam{}, time.Time{}, fmt.Errorf("exam clock precedes a saved submission: %w", ErrInvalidState)
		}
	}
	return snapshot, exam, now, nil
}

type examEndSaver interface {
	SaveExam(context.Context, string, ExamChange) error
}

func saveEffectiveEnd(ctx context.Context, store examEndSaver, snapshot ExamSnapshot, summary ExamSummary) error {
	if snapshot.End != nil || summary.State == ExamActive {
		return nil
	}
	if err := store.SaveExam(ctx, snapshot.ID, ExamChange{End: endFrom(summary)}); err != nil {
		return fmt.Errorf("save exam result: %w", err)
	}
	return nil
}

func endFrom(summary ExamSummary) *ExamEnd {
	if summary.Score == nil || summary.EndedAt == nil {
		return nil
	}
	return &ExamEnd{EndedAt: *summary.EndedAt, Score: *summary.Score, Abandoned: summary.State == ExamAbandoned}
}

func answerFrom(feedback Feedback) Answer {
	return Answer{AnswerPosition: feedback.AnswerPosition, Unsure: feedback.Unsure, SubmittedAt: feedback.SubmittedAt}
}

func examView(snapshot ExamSnapshot, exam Exam, now time.Time) ExamView {
	view := ExamView{Summary: exam.Summary(now), Slots: make([]ExamSlotView, 0, len(snapshot.Slots))}
	for _, slot := range orderedSlots(snapshot.Slots) {
		item := ExamSlotView{AttemptID: slot.AttemptID, Position: slot.Position, Question: questionView(slot.Question)}
		if a, ok := exam.attempts[slot.AttemptID]; ok {
			feedback := a.Feedback
			item.Feedback = &feedback
		}
		view.Slots = append(view.Slots, item)
	}
	return view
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
