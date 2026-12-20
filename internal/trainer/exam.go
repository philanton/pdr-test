package trainer

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// Owner is supplied by the authenticated application, never by a browser.
// Exactly one field must be present. Account ownership survives session changes.
type Owner struct {
	AccountID      string
	GuestSessionID string
}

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

// ExamEnd is the documented persisted terminal state. Outcome and end reason
// are derived; neither needs a database column.
type ExamEnd struct {
	EndedAt   time.Time
	Score     int
	Abandoned bool
}

type ExamSlotSnapshot struct {
	AttemptID string
	Position  int
	Question  QuestionData
	Answer    *Answer
}

// ExamSnapshot is domain data, not an SQL row or a public response. Adapters
// translate their nullable columns and joins into this documented shape.
type ExamSnapshot struct {
	ID            string
	Owner         Owner
	BankVersionID string
	StartedAt     time.Time
	End           *ExamEnd
	Slots         []ExamSlotSnapshot
}

type ExamAnswerChange struct {
	AttemptID string
	Answer    Answer
}

// ExamChange describes exactly what trainer decided to persist. A final answer
// and End travel together in one call within the application's transaction.
type ExamChange struct {
	Answer *ExamAnswerChange
	End    *ExamEnd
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

type ReviewItem struct {
	Position int
	Question Question
	Attempt  Attempt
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

type ExamStatus struct {
	ActiveExam    *ExamSummary
	LastEndedExam *ExamSummary
}

type StartExamResult struct {
	Exam    ExamView
	Created bool
}

// ExamStore handles one operation inside a caller-owned transaction. LockExam
// must lock the row until that transaction ends, enforce ownership, and return
// ErrNotFound for missing or inaccessible exams. Now must sample fresh time at
// the call, not reuse transaction-start time. Service calls it AFTER locking.
// SaveExam applies only the supplied changes without committing the transaction.
type ExamStore interface {
	LockExam(context.Context, Owner, string) (ExamSnapshot, error)
	Now(context.Context) (time.Time, error)
	SaveExam(context.Context, string, ExamChange) error
}

// ExamStartStore serializes starts even when no active exam exists. LockOwner
// must lock an existing owner resource; LockActiveExam also locks any returned
// unfinished exam. ErrNotFound from LockActiveExam means there is none.
// For guests, LockOwner must share auth's session-row lock, retained through
// commit even when auth retired that guest credential in the same transaction.
type ExamStartStore interface {
	LockOwner(context.Context, Owner) error
	LockActiveExam(context.Context, Owner) (ExamSnapshot, error)
	Now(context.Context) (time.Time, error)
	ActiveCatalog(context.Context) (Catalog, error)
	InsertExam(context.Context, ExamSnapshot) error
	SaveExam(context.Context, string, ExamChange) error
}

// ExamStatusStore supports the trainer part of session/home state and the
// effective active-exam gate. LockLatestEndedExam returns the latest result for
// this owner by end time, with ID as deterministic tie-break, or ErrNotFound.
type ExamStatusStore interface {
	LockOwner(context.Context, Owner) error
	LockActiveExam(context.Context, Owner) (ExamSnapshot, error)
	LockLatestEndedExam(context.Context, Owner) (ExamSnapshot, error)
	Now(context.Context) (time.Time, error)
	SaveExam(context.Context, string, ExamChange) error
}

type examEndSaver interface {
	SaveExam(context.Context, string, ExamChange) error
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

func (s Service) StartExam(ctx context.Context, store ExamStartStore, owner Owner) (StartExamResult, error) {
	if err := owner.validate(); err != nil {
		return StartExamResult{}, err
	}
	if err := store.LockOwner(ctx, owner); err != nil {
		return StartExamResult{}, fmt.Errorf("lock exam owner: %w", err)
	}
	existing, err := store.LockActiveExam(ctx, owner)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return StartExamResult{}, fmt.Errorf("lock active exam: %w", err)
	}
	if err == nil {
		if existing.Owner != owner {
			return StartExamResult{}, ErrNotFound
		}
		exam, err := restoreExam(existing)
		if err != nil {
			return StartExamResult{}, err
		}
		if existing.End != nil {
			return StartExamResult{}, fmt.Errorf("active lookup returned ended exam: %w", ErrInvalidState)
		}
		now, err := store.Now(ctx)
		if err != nil {
			return StartExamResult{}, fmt.Errorf("sample resume time after locks: %w", err)
		}
		if now.IsZero() || now.Before(existing.StartedAt) {
			return StartExamResult{}, fmt.Errorf("resume clock precedes exam start: %w", ErrInvalidState)
		}
		summary := exam.Summary(now)
		if summary.State == ExamActive {
			return StartExamResult{Exam: examView(existing, exam, now)}, nil
		}
		if err := saveEffectiveEnd(ctx, store, existing, summary); err != nil {
			return StartExamResult{}, err
		}
	}
	if s.newID == nil || s.intN == nil {
		return StartExamResult{}, fmt.Errorf("exam creation: initialize trainer with NewService: %w", ErrInvalid)
	}
	catalog, err := store.ActiveCatalog(ctx)
	if err != nil {
		return StartExamResult{}, fmt.Errorf("load active bank: %w", err)
	}
	if err := validateCatalogData(catalog); err != nil {
		return StartExamResult{}, err
	}
	questions := make([]Question, len(catalog.Questions))
	data := make(map[string]QuestionData, len(catalog.Questions))
	for i, q := range catalog.Questions {
		questions[i] = q.Question
		data[q.Question.ID] = q
	}
	selected, err := SelectQuestions(questions, s.intN)
	if err != nil {
		return StartExamResult{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return StartExamResult{}, fmt.Errorf("sample new exam time after locks: %w", err)
	}
	snapshot := ExamSnapshot{ID: s.newID(), Owner: owner, BankVersionID: catalog.BankVersionID, StartedAt: now,
		Slots: make([]ExamSlotSnapshot, len(selected))}
	for i, q := range selected {
		snapshot.Slots[i] = ExamSlotSnapshot{AttemptID: s.newID(), Position: i + 1, Question: data[q.ID]}
	}
	exam, err := restoreExam(snapshot)
	if err != nil {
		return StartExamResult{}, err
	}
	if err := store.InsertExam(ctx, snapshot); err != nil {
		return StartExamResult{}, fmt.Errorf("insert exam and ticket: %w", err)
	}
	return StartExamResult{Exam: examView(snapshot, exam, now), Created: true}, nil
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

// ExamStatus returns effective owner state, materializing overdue expiry before
// querying the latest result. App can use this in a transaction with auth without
// inspecting an exam aggregate or making trainer persistence decisions.
func (s Service) ExamStatus(ctx context.Context, store ExamStatusStore, owner Owner) (ExamStatus, error) {
	if err := owner.validate(); err != nil {
		return ExamStatus{}, err
	}
	if err := store.LockOwner(ctx, owner); err != nil {
		return ExamStatus{}, fmt.Errorf("lock exam owner: %w", err)
	}
	status := ExamStatus{}
	active, err := store.LockActiveExam(ctx, owner)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ExamStatus{}, fmt.Errorf("load active exam: %w", err)
	}
	if err == nil {
		if active.Owner != owner {
			return ExamStatus{}, ErrNotFound
		}
		if active.End != nil {
			return ExamStatus{}, fmt.Errorf("active lookup returned ended exam: %w", ErrInvalidState)
		}
		exam, err := restoreExam(active)
		if err != nil {
			return ExamStatus{}, err
		}
		now, err := store.Now(ctx)
		if err != nil {
			return ExamStatus{}, fmt.Errorf("sample active exam time after locks: %w", err)
		}
		if now.IsZero() || now.Before(active.StartedAt) {
			return ExamStatus{}, fmt.Errorf("status clock precedes exam start: %w", ErrInvalidState)
		}
		summary := exam.Summary(now)
		if summary.State == ExamActive {
			status.ActiveExam = &summary
		} else if err := saveEffectiveEnd(ctx, store, active, summary); err != nil {
			return ExamStatus{}, err
		}
	}
	last, err := store.LockLatestEndedExam(ctx, owner)
	if errors.Is(err, ErrNotFound) {
		return status, nil
	}
	if err != nil {
		return ExamStatus{}, fmt.Errorf("load latest exam result: %w", err)
	}
	if last.Owner != owner {
		return ExamStatus{}, ErrNotFound
	}
	if last.End == nil {
		return ExamStatus{}, fmt.Errorf("latest result has no saved end: %w", ErrInvalidState)
	}
	exam, err := restoreExam(last)
	if err != nil {
		return ExamStatus{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return ExamStatus{}, fmt.Errorf("sample latest result time after lock: %w", err)
	}
	if now.Before(last.End.EndedAt) {
		return ExamStatus{}, fmt.Errorf("status clock precedes exam end: %w", ErrInvalidState)
	}
	summary := exam.Summary(now)
	status.LastEndedExam = &summary
	return status, nil
}

func (e *ExamConflict) Error() string { return e.Cause.Error() }

func (e *ExamConflict) Unwrap() error { return e.Cause }

func (o Owner) validate() error {
	if (o.AccountID == "") == (o.GuestSessionID == "") {
		return fmt.Errorf("owner: supply exactly one account or guest session ID: %w", ErrInvalid)
	}
	return nil
}

func (e Exam) clone() Exam {
	next := e
	next.attempts = make(map[string]Attempt, len(e.attempts))
	for id, a := range e.attempts {
		next.attempts[id] = a
	}
	return next
}

// restoreExam validates the storage boundary before directly restoring an
// aggregate. It never re-submits answers or guesses historical event ordering.
func restoreExam(snapshot ExamSnapshot) (exam Exam, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("restore exam %s: %w: %v", snapshot.ID, ErrInvalidState, err)
		}
	}()
	if err := snapshot.Owner.validate(); err != nil {
		return Exam{}, err
	}
	if snapshot.BankVersionID == "" || len(snapshot.Slots) != ExamQuestionCount {
		return Exam{}, fmt.Errorf("supply pinned bank and 20 slots")
	}
	slots := orderedSlots(snapshot.Slots)
	ticket := make([]ExamQuestion, len(slots))
	for i, slot := range slots {
		if slot.Position != i+1 || slot.Question.Question.BankVersionID != snapshot.BankVersionID {
			return Exam{}, fmt.Errorf("slots must have positions 1–20 in the pinned bank")
		}
		if err := validateQuestionData(slot.Question); err != nil {
			return Exam{}, err
		}
		ticket[i] = ExamQuestion{AttemptID: slot.AttemptID, Question: slot.Question.Question}
	}
	exam, err = NewExam(snapshot.ID, ticket, snapshot.StartedAt)
	if err != nil {
		return Exam{}, err
	}
	var latest, latestWrong time.Time
	correct, wrong := 0, 0
	for _, slot := range slots {
		if slot.Answer == nil {
			continue
		}
		a := *slot.Answer
		if a.SubmittedAt.Before(snapshot.StartedAt) || !a.SubmittedAt.Before(snapshot.StartedAt.Add(ExamDuration)) {
			return Exam{}, fmt.Errorf("answer time must be within the exam's open interval")
		}
		feedback, err := evaluate(slot.Question.Question, a.AnswerPosition, a.Unsure, a.SubmittedAt)
		if err != nil {
			return Exam{}, err
		}
		exam.attempts[slot.AttemptID] = Attempt{ID: slot.AttemptID, QuestionID: slot.Question.Question.ID, Feedback: feedback}
		if feedback.Correct {
			correct++
		} else {
			wrong++
			if a.SubmittedAt.After(latestWrong) {
				latestWrong = a.SubmittedAt
			}
		}
		if a.SubmittedAt.After(latest) {
			latest = a.SubmittedAt
		}
	}
	terminalAnswers := wrong >= 3 || len(exam.attempts) == ExamQuestionCount
	if wrong > 3 {
		return Exam{}, fmt.Errorf("answers cannot continue after the third mistake")
	}
	if wrong == 3 && latest.After(latestWrong) {
		return Exam{}, fmt.Errorf("a submission follows the terminal third mistake")
	}
	if snapshot.End == nil {
		if terminalAnswers {
			return Exam{}, fmt.Errorf("terminal answers must have an atomic saved result")
		}
		return exam, nil
	}
	end := *snapshot.End
	deadline := snapshot.StartedAt.Add(ExamDuration)
	if end.EndedAt.IsZero() || end.EndedAt.Before(snapshot.StartedAt) || end.EndedAt.Before(latest) || end.EndedAt.After(deadline) || end.Score != correct {
		return Exam{}, fmt.Errorf("terminal time and score must match the submitted answers and deadline")
	}
	if end.Abandoned {
		if terminalAnswers || !end.EndedAt.Before(deadline) {
			return Exam{}, fmt.Errorf("abandonment must precede any other terminal condition")
		}
	} else if terminalAnswers {
		if !end.EndedAt.Equal(latest) {
			return Exam{}, fmt.Errorf("terminal answer time must equal exam end time")
		}
	} else if !end.EndedAt.Equal(deadline) {
		return Exam{}, fmt.Errorf("an incomplete non-abandoned exam must end at its deadline")
	}
	exam.endedAt, exam.abandoned = end.EndedAt, end.Abandoned
	return exam, nil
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

func orderedSlots(slots []ExamSlotSnapshot) []ExamSlotSnapshot {
	ordered := append([]ExamSlotSnapshot(nil), slots...)
	slices.SortFunc(ordered, func(a, b ExamSlotSnapshot) int { return comparePosition(a.Position, b.Position) })
	return ordered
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
