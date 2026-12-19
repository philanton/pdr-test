package trainer_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

type memoryStore struct {
	exams            map[string]trainer.ExamSnapshot
	practice         map[string]trainer.PracticeSnapshot
	catalog          trainer.Catalog
	history          []trainer.Attempt
	now              time.Time
	locked           bool
	ownerLocked      bool
	afterLock        func()
	calls            []string
	changes          []trainer.ExamChange
	inserts          int
	practiceInserts  int
	failAt           string
	wantContext      context.Context
	lastHistoryTopic string
}

var storageFailure = errors.New("storage unavailable")
var accountOwner = trainer.Owner{AccountID: "account-1"}

func dataCatalog(n int) trainer.Catalog {
	c := trainer.Catalog{BankVersionID: "bank-1", Topics: []trainer.Topic{{ID: "topic-1", Number: 1, Title: "Synthetic topic"}}}
	for _, q := range catalog(n) {
		c.Questions = append(c.Questions, trainer.QuestionData{Question: q, Content: trainer.QuestionContent{Prompt: "Synthetic question", Options: []trainer.AnswerOption{
			{Position: 1, Text: "First"}, {Position: 2, Text: "Second"}, {Position: 3, Text: "Third"},
		}}})
	}
	return c
}

func snapshot() trainer.ExamSnapshot {
	c := dataCatalog(20)
	s := trainer.ExamSnapshot{ID: "exam-1", Owner: accountOwner, BankVersionID: c.BankVersionID, StartedAt: start}
	for i, q := range c.Questions {
		s.Slots = append(s.Slots, trainer.ExamSlotSnapshot{AttemptID: fmt.Sprintf("slot-%02d", i), Position: i + 1, Question: q})
	}
	return s
}

func newMemory() *memoryStore {
	return &memoryStore{exams: map[string]trainer.ExamSnapshot{"exam-1": snapshot()}, practice: make(map[string]trainer.PracticeSnapshot), catalog: dataCatalog(25), now: start}
}

func (m *memoryStore) call(ctx context.Context, name string) error {
	m.calls = append(m.calls, name)
	if m.wantContext != nil && ctx != m.wantContext {
		return errors.New("request context was replaced")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.failAt == name {
		return storageFailure
	}
	return nil
}

func (m *memoryStore) LockExam(ctx context.Context, owner trainer.Owner, id string) (trainer.ExamSnapshot, error) {
	if err := m.call(ctx, "lock-exam"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	m.locked = true
	if m.afterLock != nil {
		m.afterLock()
	}
	s, ok := m.exams[id]
	if !ok || s.Owner != owner {
		return trainer.ExamSnapshot{}, trainer.ErrNotFound
	}
	return copySnapshot(s), nil
}

func copySnapshot(s trainer.ExamSnapshot) trainer.ExamSnapshot {
	s.Slots = append([]trainer.ExamSlotSnapshot(nil), s.Slots...)
	for i := range s.Slots {
		if s.Slots[i].Answer != nil {
			a := *s.Slots[i].Answer
			s.Slots[i].Answer = &a
		}
	}
	if s.End != nil {
		end := *s.End
		s.End = &end
	}
	return s
}

func (m *memoryStore) Now(ctx context.Context) (time.Time, error) {
	if err := m.call(ctx, "now"); err != nil {
		return time.Time{}, err
	}
	if !m.locked && !m.ownerLocked {
		return time.Time{}, errors.New("time was sampled before lock")
	}
	return m.now, nil
}

func (m *memoryStore) SaveExam(ctx context.Context, id string, change trainer.ExamChange) error {
	if err := m.call(ctx, "save-exam"); err != nil {
		return err
	}
	if !m.locked {
		return errors.New("write without exam lock")
	}
	s := copySnapshot(m.exams[id])
	if change.Answer != nil {
		for i := range s.Slots {
			if s.Slots[i].AttemptID == change.Answer.AttemptID {
				a := change.Answer.Answer
				s.Slots[i].Answer = &a
			}
		}
	}
	if change.End != nil {
		end := *change.End
		s.End = &end
	}
	m.exams[id] = s
	m.changes = append(m.changes, change)
	return nil
}

func (m *memoryStore) LockOwner(ctx context.Context, owner trainer.Owner) error {
	if err := m.call(ctx, "lock-owner"); err != nil {
		return err
	}
	m.ownerLocked = true
	return nil
}

func (m *memoryStore) LockActiveExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	if err := m.call(ctx, "lock-active"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	if !m.ownerLocked {
		return trainer.ExamSnapshot{}, errors.New("active lookup without owner lock")
	}
	for _, s := range m.exams {
		if s.Owner == owner && s.End == nil {
			m.locked = true
			if m.afterLock != nil {
				m.afterLock()
			}
			return copySnapshot(s), nil
		}
	}
	return trainer.ExamSnapshot{}, trainer.ErrNotFound
}

func (m *memoryStore) ActiveCatalog(ctx context.Context) (trainer.Catalog, error) {
	if err := m.call(ctx, "catalog"); err != nil {
		return trainer.Catalog{}, err
	}
	return m.catalog, nil
}

func (m *memoryStore) InsertExam(ctx context.Context, s trainer.ExamSnapshot) error {
	if err := m.call(ctx, "insert-exam"); err != nil {
		return err
	}
	if !m.ownerLocked {
		return errors.New("insert without owner lock")
	}
	if _, exists := m.exams[s.ID]; exists {
		return trainer.ErrConflict
	}
	for _, existing := range m.exams {
		if existing.Owner == s.Owner && existing.End == nil {
			return trainer.ErrConflict
		}
	}
	m.exams[s.ID] = copySnapshot(s)
	m.inserts++
	return nil
}

func service() trainer.Service {
	seq := 0
	return trainer.Service{NewID: func() string { seq++; return fmt.Sprintf("new-%03d", seq) }, IntN: func(n int) int { return n - 1 }}
}

func examCmd() trainer.ExamCommand { return trainer.ExamCommand{Owner: accountOwner, ExamID: "exam-1"} }

func serviceSubmit(t *testing.T, m *memoryStore, slot, answer int, unsure bool) trainer.ExamAnswerResult {
	t.Helper()
	// A fresh service and a reloaded snapshot for every request exercise the
	// public application entry point rather than retaining an aggregate in RAM.
	m.locked = false
	result, err := service().SubmitExamAnswer(context.Background(), m, trainer.SubmitExamAnswerCommand{ExamCommand: examCmd(), AttemptID: fmt.Sprintf("slot-%02d", slot), AnswerPosition: answer, Unsure: unsure})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestServiceSubmissionsReloadAndAtomicTermination(t *testing.T) {
	for _, mistakes := range []int{0, 2, 3} {
		t.Run(fmt.Sprintf("%d mistakes", mistakes), func(t *testing.T) {
			m := newMemory()
			for i := 0; i < 20; i++ {
				m.now = start.Add(time.Duration(i) * time.Second)
				answer := 2
				if i >= 20-mistakes {
					answer = 1
				}
				got := serviceSubmit(t, m, i, answer, true)
				if got.Exam.AnsweredCount != i+1 {
					t.Fatalf("reloaded count: %+v", got)
				}
				change := m.changes[len(m.changes)-1]
				if change.Answer == nil || (change.End != nil) != (i == 19) {
					t.Fatalf("non-atomic or premature result: %+v", change)
				}
			}
			view, err := service().GetExam(context.Background(), m, examCmd())
			if err != nil {
				t.Fatal(err)
			}
			want, reason := trainer.ExamPassed, trainer.EndComplete
			if mistakes == 3 {
				want, reason = trainer.ExamFailed, trainer.EndThirdMistake
			}
			if view.Summary.State != want || view.Summary.EndReason != reason || *view.Summary.Score != 20-mistakes || len(m.changes) != 20 {
				t.Fatalf("reloaded terminal exam: %+v", view.Summary)
			}
			if len(view.Slots) != 20 || view.Slots[19].Feedback == nil {
				t.Fatal("missing saved feedback")
			}
			before := len(m.changes)
			retry := serviceSubmit(t, m, 19, 1+boolInt(mistakes == 0), true)
			if len(m.changes) != before || retry.Exam.State != want {
				t.Fatal("terminal replay wrote or lost current state")
			}
		})
	}
	// End well before completion, on the third wrong answer.
	m := newMemory()
	for i := 0; i < 3; i++ {
		serviceSubmit(t, m, i, 1, false)
	}
	if m.exams["exam-1"].End == nil || m.exams["exam-1"].End.Score != 0 {
		t.Fatal("third mistake did not save terminal result")
	}
	_, err := service().SubmitExamAnswer(context.Background(), m, trainer.SubmitExamAnswerCommand{ExamCommand: examCmd(), AttemptID: "slot-03", AnswerPosition: 2})
	var conflict *trainer.ExamConflict
	if !errors.Is(err, trainer.ErrConflict) || !errors.As(err, &conflict) || conflict.Exam.State != trainer.ExamFailed || len(m.changes) != 3 {
		t.Fatalf("post-terminal conflict: %v", err)
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func TestServiceClockAfterLockAndReplayWrites(t *testing.T) {
	m := newMemory()
	serviceSubmit(t, m, 0, 2, true)
	deadline := start.Add(trainer.ExamDuration)
	m.now = deadline.Add(-time.Nanosecond)
	m.afterLock = func() { m.now = deadline }
	m.calls = nil
	_, err := service().SubmitExamAnswer(context.Background(), m, trainer.SubmitExamAnswerCommand{ExamCommand: examCmd(), AttemptID: "slot-01", AnswerPosition: 2})
	if !errors.Is(err, trainer.ErrConflict) || !reflect.DeepEqual(m.calls, []string{"lock-exam", "now"}) || len(m.changes) != 1 || m.exams["exam-1"].End != nil {
		t.Fatalf("deadline after waiting for lock: %v calls=%v writes=%d", err, m.calls, len(m.changes))
	}
	retry := serviceSubmit(t, m, 0, 2, true)
	if retry.Exam.EndReason != trainer.EndExpired || !retry.Feedback.SubmittedAt.Equal(start) || len(m.changes) != 1 {
		t.Fatalf("expired replay: %+v", retry)
	}
	for _, cmd := range []trainer.SubmitExamAnswerCommand{
		{ExamCommand: examCmd(), AttemptID: "slot-00", AnswerPosition: 1, Unsure: true},
		{ExamCommand: examCmd(), AttemptID: "slot-00", AnswerPosition: 2, Unsure: false},
	} {
		if _, err := service().SubmitExamAnswer(context.Background(), m, cmd); !errors.Is(err, trainer.ErrConflict) || len(m.changes) != 1 {
			t.Fatalf("changed retry wrote: %v", err)
		}
	}
}

func TestServiceAbandonReviewAndExpiry(t *testing.T) {
	m := newMemory()
	serviceSubmit(t, m, 9, 1, true)
	serviceSubmit(t, m, 2, 2, true)
	serviceSubmit(t, m, 1, 1, false)
	serviceSubmit(t, m, 0, 2, false)
	if _, err := service().ReviewExam(context.Background(), m, examCmd()); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("active review: %v", err)
	}
	m.now = start.Add(time.Minute)
	view, err := service().AbandonExam(context.Background(), m, examCmd())
	if err != nil || view.Summary.State != trainer.ExamAbandoned || *view.Summary.Score != 2 || len(m.changes) != 5 || m.changes[4].Answer != nil {
		t.Fatalf("abandon: %+v %v", view.Summary, err)
	}
	m.now = start.Add(time.Hour)
	if _, err := service().AbandonExam(context.Background(), m, examCmd()); err != nil || len(m.changes) != 5 {
		t.Fatalf("abandon replay: %v", err)
	}
	serviceSubmit(t, m, 2, 2, true)
	if len(m.changes) != 5 {
		t.Fatal("answer replay after abandonment wrote")
	}
	review, err := service().ReviewExam(context.Background(), m, examCmd())
	if err != nil {
		t.Fatal(err)
	}
	var positions []int
	for _, item := range review.Items {
		positions = append(positions, item.Position)
	}
	if !reflect.DeepEqual(positions, []int{2, 3, 10}) {
		t.Fatalf("review order/filter: %v", positions)
	}
	for _, correct := range []int{17, 18, 19} {
		m := newMemory()
		for i := 0; i < correct; i++ {
			serviceSubmit(t, m, i, 2, false)
		}
		m.now = start.Add(trainer.ExamDuration)
		if _, err := service().AbandonExam(context.Background(), m, examCmd()); !errors.Is(err, trainer.ErrConflict) || len(m.changes) != correct {
			t.Fatalf("expired abandon wrote: %v", err)
		}
		view, err := service().GetExam(context.Background(), m, examCmd())
		want := trainer.ExamFailed
		if correct >= 18 {
			want = trainer.ExamPassed
		}
		if err != nil || view.Summary.State != want || view.Summary.EndReason != trainer.EndExpired || !view.Summary.EndedAt.Equal(m.now) || m.exams["exam-1"].End == nil || len(m.changes) != correct+1 {
			t.Fatalf("expiry read: %+v %v", view.Summary, err)
		}
		if _, err := service().GetExam(context.Background(), m, examCmd()); err != nil || len(m.changes) != correct+1 {
			t.Fatalf("expiry read repeated write: %v", err)
		}
	}
}

func TestServiceStartResumeAndReplaceExpired(t *testing.T) {
	m := newMemory()
	s := service()
	serviceSubmit(t, m, 3, 2, false)
	m.now = start.Add(time.Minute)
	resumed, err := s.StartExam(context.Background(), m, accountOwner)
	if err != nil || resumed.Created || resumed.Exam.Summary.ID != "exam-1" || !resumed.Exam.Summary.StartedAt.Equal(start) || resumed.Exam.Slots[3].Feedback == nil || m.inserts != 0 {
		t.Fatalf("resume: %+v %v", resumed, err)
	}
	m.now = start.Add(trainer.ExamDuration)
	created, err := s.StartExam(context.Background(), m, accountOwner)
	if err != nil || !created.Created || created.Exam.Summary.ID == "exam-1" || m.inserts != 1 || m.exams["exam-1"].End == nil {
		t.Fatalf("replace expired: %+v %v", created, err)
	}
	if len(created.Exam.Slots) != 20 || created.Exam.Slots[0].Question.ID != "q-024" || !created.Exam.Summary.DeadlineAt.Equal(m.now.Add(trainer.ExamDuration)) {
		t.Fatalf("new ticket/deadline: %+v", created)
	}
	m = newMemory()
	m.exams = make(map[string]trainer.ExamSnapshot)
	m.calls = nil
	guest := trainer.Owner{GuestSessionID: "guest-session"}
	created, err = service().StartExam(context.Background(), m, guest)
	if err != nil || !created.Created || m.exams[created.Exam.Summary.ID].Owner != guest || !reflect.DeepEqual(m.calls[:3], []string{"lock-owner", "lock-active", "catalog"}) {
		t.Fatalf("guest creation: %+v %v calls=%v", created, err, m.calls)
	}
}

func TestServiceRestoresUnorderedSlotsAndHidesUnsubmittedSolutions(t *testing.T) {
	m := newMemory()
	s := m.exams["exam-1"]
	slices.Reverse(s.Slots)
	m.exams["exam-1"] = s
	serviceSubmit(t, m, 0, 1, false)
	view, err := service().GetExam(context.Background(), m, examCmd())
	if err != nil {
		t.Fatal(err)
	}
	if view.Slots[0].Position != 1 || view.Slots[0].Feedback == nil || view.Slots[0].Feedback.CorrectAnswerPosition != 2 || view.Slots[1].Feedback != nil {
		t.Fatal("unsafe feedback or unordered slots")
	}
	// Public views cannot carry a solution outside submitted feedback.
	if _, exists := reflect.TypeFor[trainer.QuestionView]().FieldByName("CorrectAnswerPosition"); exists {
		t.Fatal("question view exposes a solution")
	}
	view.Slots[0].Question.Content.Options[0].Text = "mutated"
	if m.exams["exam-1"].Slots[19].Question.Content.Options[0].Text == "mutated" {
		t.Fatal("public view aliases stored content")
	}
}

func TestServiceExamErrorsAndContext(t *testing.T) {
	for _, stage := range []string{"lock-exam", "now", "save-exam"} {
		m := newMemory()
		m.failAt = stage
		_, err := service().SubmitExamAnswer(context.Background(), m, trainer.SubmitExamAnswerCommand{ExamCommand: examCmd(), AttemptID: "slot-00", AnswerPosition: 2})
		if !errors.Is(err, storageFailure) || len(m.changes) != 0 {
			t.Fatalf("%s failure: %v", stage, err)
		}
	}
	m := newMemory()
	ctx, cancel := context.WithCancel(context.Background())
	m.wantContext = ctx
	if _, err := service().GetExam(ctx, m, examCmd()); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := service().GetExam(ctx, m, examCmd()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	for _, cmd := range []trainer.ExamCommand{{Owner: accountOwner, ExamID: "missing"}, {Owner: trainer.Owner{AccountID: "other"}, ExamID: "exam-1"}} {
		if _, err := service().GetExam(context.Background(), newMemory(), cmd); !errors.Is(err, trainer.ErrNotFound) {
			t.Fatalf("ownership/missing: %v", err)
		}
	}
	for _, cmd := range []trainer.ExamCommand{{}, {Owner: accountOwner}, {Owner: trainer.Owner{AccountID: "a", GuestSessionID: "g"}, ExamID: "exam-1"}} {
		if _, err := service().GetExam(context.Background(), newMemory(), cmd); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("invalid command: %v", err)
		}
	}
}

func TestServiceRejectsInvalidPersistedExams(t *testing.T) {
	for name, edit := range map[string]func(*trainer.ExamSnapshot){
		"duplicate slot":     func(s *trainer.ExamSnapshot) { s.Slots[1].Position = 1 },
		"duplicate question": func(s *trainer.ExamSnapshot) { s.Slots[1].Question = s.Slots[0].Question },
		"wrong bank":         func(s *trainer.ExamSnapshot) { s.BankVersionID = "different" },
		"invalid answer": func(s *trainer.ExamSnapshot) {
			s.Slots[0].Answer = &trainer.Answer{AnswerPosition: 9, SubmittedAt: start}
		},
		"late answer": func(s *trainer.ExamSnapshot) {
			s.Slots[0].Answer = &trainer.Answer{AnswerPosition: 2, SubmittedAt: start.Add(trainer.ExamDuration)}
		},
		"partial terminal write": func(s *trainer.ExamSnapshot) {
			for i := 0; i < 3; i++ {
				s.Slots[i].Answer = &trainer.Answer{AnswerPosition: 1, SubmittedAt: start}
			}
		},
		"answer after third mistake": func(s *trainer.ExamSnapshot) {
			for i := 0; i < 3; i++ {
				s.Slots[i].Answer = &trainer.Answer{AnswerPosition: 1, SubmittedAt: start}
			}
			s.Slots[3].Answer = &trainer.Answer{AnswerPosition: 2, SubmittedAt: start.Add(time.Second)}
			s.End = &trainer.ExamEnd{EndedAt: start.Add(time.Second), Score: 1}
		},
		"wrong score": func(s *trainer.ExamSnapshot) {
			s.End = &trainer.ExamEnd{EndedAt: start.Add(trainer.ExamDuration), Score: 1}
		},
		"early terminal": func(s *trainer.ExamSnapshot) { s.End = &trainer.ExamEnd{EndedAt: start.Add(time.Minute)} },
		"late abandonment": func(s *trainer.ExamSnapshot) {
			s.End = &trainer.ExamEnd{EndedAt: start.Add(trainer.ExamDuration), Abandoned: true}
		},
		"missing prompt": func(s *trainer.ExamSnapshot) { s.Slots[0].Question.Content.Prompt = "" },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMemory()
			s := copySnapshot(m.exams["exam-1"])
			edit(&s)
			m.exams[s.ID] = s
			_, err := service().GetExam(context.Background(), m, examCmd())
			if !errors.Is(err, trainer.ErrInvalidState) || errors.Is(err, trainer.ErrInvalid) || len(m.changes) != 0 {
				t.Fatalf("bad stored state: %v", err)
			}
		})
	}
}
