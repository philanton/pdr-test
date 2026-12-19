package trainer

import (
	"fmt"
	"time"
)

const (
	ExamQuestionCount = 20
	ExamDuration      = 20 * time.Minute
)

type ExamState string

const (
	ExamActive    ExamState = "active"
	ExamPassed    ExamState = "passed"
	ExamFailed    ExamState = "failed"
	ExamAbandoned ExamState = "abandoned"
)

type EndReason string

const (
	EndComplete     EndReason = "complete"
	EndThirdMistake EndReason = "third_mistake"
	EndExpired      EndReason = "expired"
	EndAbandoned    EndReason = "abandoned"
)

// ExamQuestion is a fixed ticket entry with its answer retry correlation key.
type ExamQuestion struct {
	AttemptID string
	Question  Question
}

// Exam is an immutable domain snapshot. A successful transition returns a new
// snapshot; the original remains unchanged, including on a conflict.
type Exam struct {
	id        string
	startedAt time.Time
	ticket    []ExamQuestion
	attempts  map[string]Attempt
	endedAt   time.Time
	abandoned bool
}

type ExamSummary struct {
	ID             string
	State          ExamState
	StartedAt      time.Time
	DeadlineAt     time.Time
	EndedAt        *time.Time
	ServerTime     time.Time
	TotalQuestions int
	AnsweredCount  int
	CorrectCount   int
	WrongCount     int
	Score          *int
	EndReason      EndReason // Empty while active.
}

func NewExam(id string, ticket []ExamQuestion, startedAt time.Time) (Exam, error) {
	if id == "" || startedAt.IsZero() {
		return Exam{}, fmt.Errorf("exam: supply ID and start time: %w", ErrInvalid)
	}
	if len(ticket) != ExamQuestionCount {
		return Exam{}, fmt.Errorf("ticket: must contain exactly 20 questions: %w", ErrInvalid)
	}
	questions := make([]Question, len(ticket))
	seen := make(map[string]bool, len(ticket))
	for i, slot := range ticket {
		if slot.AttemptID == "" || seen[slot.AttemptID] {
			return Exam{}, fmt.Errorf("ticket: supply distinct nonempty attempt IDs: %w", ErrInvalid)
		}
		seen[slot.AttemptID] = true
		questions[i] = slot.Question
	}
	if err := validateCatalog(questions); err != nil {
		return Exam{}, err
	}
	return Exam{id: id, startedAt: startedAt, ticket: append([]ExamQuestion(nil), ticket...), attempts: make(map[string]Attempt)}, nil
}

// Ticket returns the original ordered ticket, without exposing mutable state.
func (e Exam) Ticket() []ExamQuestion {
	return append([]ExamQuestion(nil), e.ticket...)
}

// Attempts returns only submitted answers in ticket order. Unanswered slots
// cannot erase a result when this history is used for progress.
func (e Exam) Attempts() []Attempt {
	var attempts []Attempt
	for _, slot := range e.ticket {
		if attempt, ok := e.attempts[slot.AttemptID]; ok {
			attempts = append(attempts, attempt)
		}
	}
	return attempts
}

// Summary derives effective expiry without changing the snapshot. Callers
// persist the resulting score and end time under their exam transaction lock.
// Terminal answer events take precedence over a later read after the deadline.
func (e Exam) Summary(now time.Time) ExamSummary {
	s := ExamSummary{ID: e.id, State: ExamActive, StartedAt: e.startedAt,
		DeadlineAt: e.startedAt.Add(ExamDuration), ServerTime: now, TotalQuestions: ExamQuestionCount}
	for _, a := range e.attempts {
		s.AnsweredCount++
		if a.Feedback.Correct {
			s.CorrectCount++
		} else {
			s.WrongCount++
		}
	}
	var endedAt time.Time
	switch {
	case e.abandoned:
		s.State, s.EndReason, endedAt = ExamAbandoned, EndAbandoned, e.endedAt
	case s.WrongCount >= 3:
		s.State, s.EndReason, endedAt = ExamFailed, EndThirdMistake, e.endedAt
	case s.AnsweredCount == ExamQuestionCount:
		s.State, s.EndReason, endedAt = ExamPassed, EndComplete, e.endedAt
	case !now.Before(s.DeadlineAt):
		s.State, s.EndReason, endedAt = ExamFailed, EndExpired, s.DeadlineAt
		if s.CorrectCount >= 18 {
			s.State = ExamPassed
		}
	}
	if s.State != ExamActive {
		s.EndedAt = &endedAt
		score := s.CorrectCount
		s.Score = &score
	}
	return s
}

// Submit locks one answer. Retry comparison deliberately precedes the terminal
// and deadline checks; a matching committed payload always returns its feedback.
func (e Exam) Submit(attemptID string, answerPosition int, unsure bool, now time.Time) (Exam, Feedback, error) {
	if saved, ok := e.attempts[attemptID]; ok {
		if saved.Feedback.AnswerPosition != answerPosition || saved.Feedback.Unsure != unsure {
			return e, Feedback{}, fmt.Errorf("attempt %s: answer and unsure flag are locked: %w", attemptID, ErrConflict)
		}
		return e, saved.Feedback, nil
	}
	var question *Question
	for _, slot := range e.ticket {
		if slot.AttemptID == attemptID {
			q := slot.Question
			question = &q
			break
		}
	}
	if question == nil {
		return e, Feedback{}, fmt.Errorf("attempt %s: %w", attemptID, ErrNotFound)
	}
	if e.Summary(now).State != ExamActive {
		return e, Feedback{}, fmt.Errorf("exam: cannot accept a fresh answer after termination: %w", ErrConflict)
	}
	if now.Before(e.startedAt) {
		return e, Feedback{}, fmt.Errorf("submitted at: cannot precede exam start: %w", ErrInvalid)
	}
	feedback, err := evaluate(*question, answerPosition, unsure, now)
	if err != nil {
		return e, Feedback{}, err
	}
	next := e.clone()
	next.attempts[attemptID] = Attempt{ID: attemptID, QuestionID: question.ID, Feedback: feedback}
	if next.Summary(now).State != ExamActive {
		next.endedAt = now
	}
	return next, feedback, nil
}

func (e Exam) Abandon(now time.Time) (Exam, error) {
	if e.abandoned {
		return e, nil
	}
	if e.Summary(now).State != ExamActive {
		return e, fmt.Errorf("exam: only an active exam can be abandoned: %w", ErrConflict)
	}
	if now.IsZero() || now.Before(e.startedAt) {
		return e, fmt.Errorf("abandoned at: must be at or after exam start: %w", ErrInvalid)
	}
	next := e.clone()
	next.endedAt = now
	next.abandoned = true
	return next, nil
}

type ReviewItem struct {
	Position int
	Question Question
	Attempt  Attempt
}

func (e Exam) Review(now time.Time) ([]ReviewItem, error) {
	if e.Summary(now).State == ExamActive {
		return nil, fmt.Errorf("review: finish the exam first: %w", ErrConflict)
	}
	items := make([]ReviewItem, 0)
	for i, slot := range e.ticket {
		a, ok := e.attempts[slot.AttemptID]
		if ok && (!a.Feedback.Correct || a.Feedback.Unsure) {
			items = append(items, ReviewItem{Position: i + 1, Question: slot.Question, Attempt: a})
		}
	}
	return items, nil
}

func (e Exam) clone() Exam {
	next := e
	next.attempts = make(map[string]Attempt, len(e.attempts))
	for id, a := range e.attempts {
		next.attempts[id] = a
	}
	return next
}
