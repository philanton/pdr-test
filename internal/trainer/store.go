package trainer

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrInvalidState = errors.New("invalid stored trainer state")

// Owner is supplied by the authenticated application, never by a browser.
// Exactly one field must be present. Account ownership survives session changes.
type Owner struct {
	AccountID      string
	GuestSessionID string
}

func (o Owner) validate() error {
	if (o.AccountID == "") == (o.GuestSessionID == "") {
		return fmt.Errorf("owner: supply exactly one account or guest session ID: %w", ErrInvalid)
	}
	return nil
}

// Answer contains the three persisted submission fields. A nil *Answer denotes
// an unanswered slot; partial nullable SQL tuples must be rejected by adapters.
type Answer struct {
	AnswerPosition int
	Unsure         bool
	SubmittedAt    time.Time
}

// ExamEnd is the documented persisted terminal state. Outcome and end reason
// are derived; neither needs a database column.
type ExamEnd struct {
	EndedAt   time.Time
	Score     int
	Abandoned bool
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
type ExamStartStore interface {
	LockOwner(context.Context, Owner) error
	LockActiveExam(context.Context, Owner) (ExamSnapshot, error)
	Now(context.Context) (time.Time, error)
	ActiveCatalog(context.Context) (Catalog, error)
	InsertExam(context.Context, ExamSnapshot) error
	SaveExam(context.Context, string, ExamChange) error
}

// PracticeSnapshot maps the documented submitted attempt plus learn_items
// ownership link. Feedback is reconstructed from the immutable question.
type PracticeSnapshot struct {
	ID         string
	AccountID  string
	QuestionID string
	Answer     Answer
}

type ProgressStore interface {
	ActiveCatalog(context.Context) (Catalog, error)
	// SubmittedAnswers returns submitted answers from this account's exams
	// (including active and imported exams) and practice in this bank. A nonempty
	// topicID limits the lookup to that entire topic; empty means the whole bank.
	// It may return only latest rows using submitted_at then ID, but must never
	// return drafts or unanswered slots.
	// One batched lookup supplies a whole topic/bank; no per-question queries.
	SubmittedAnswers(ctx context.Context, accountID, bankVersionID, topicID string) ([]Attempt, error)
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
