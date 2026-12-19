package trainer_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

var accountOwner = trainer.Owner{AccountID: "account-1"}

func snapshot() trainer.ExamSnapshot {
	c := dataCatalog(20)
	s := trainer.ExamSnapshot{ID: "exam-1", Owner: accountOwner, BankVersionID: c.BankVersionID, StartedAt: start}
	for i, q := range c.Questions {
		s.Slots = append(s.Slots, trainer.ExamSlotSnapshot{AttemptID: fmt.Sprintf("slot-%02d", i), Position: i + 1, Question: q})
	}
	return s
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

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func ticket() []trainer.ExamQuestion {
	questions := catalog(trainer.ExamQuestionCount)
	slots := make([]trainer.ExamQuestion, len(questions))
	for i, q := range questions {
		slots[i] = trainer.ExamQuestion{AttemptID: fmt.Sprintf("slot-%02d", i), Question: q}
	}
	return slots
}

func newExam(t *testing.T) trainer.Exam {
	t.Helper()
	e, err := trainer.NewExam("exam-1", ticket(), start)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func submit(t *testing.T, e trainer.Exam, slot, answer int, unsure bool, at time.Time) trainer.Exam {
	t.Helper()
	next, _, err := e.Submit(fmt.Sprintf("slot-%02d", slot), answer, unsure, at)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func (m *memoryStore) LockLatestEndedExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	if err := m.call(ctx, "lock-latest"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	var latest trainer.ExamSnapshot
	for _, e := range m.exams {
		if e.Owner != owner || e.End == nil {
			continue
		}
		if latest.ID == "" || e.End.EndedAt.After(latest.End.EndedAt) || (e.End.EndedAt.Equal(latest.End.EndedAt) && e.ID > latest.ID) {
			latest = e
		}
	}
	if latest.ID == "" {
		return trainer.ExamSnapshot{}, trainer.ErrNotFound
	}
	m.locked = true
	return copySnapshot(latest), nil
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

func TestNewServiceStartsExamWithUUIDs(t *testing.T) {
	m := newMemory()
	m.exams = make(map[string]trainer.ExamSnapshot)
	got, err := trainer.NewService().StartExam(context.Background(), m, accountOwner)
	if err != nil || !got.Created || len(got.Exam.Slots) != trainer.ExamQuestionCount {
		t.Fatalf("start exam: %+v, %v", got, err)
	}
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	examID := got.Exam.Summary.ID
	if !uuid.MatchString(examID) {
		t.Fatalf("invalid exam ID: %q", examID)
	}
	ids := map[string]bool{examID: true}
	questions := map[string]bool{}
	for _, slot := range got.Exam.Slots {
		if !uuid.MatchString(slot.AttemptID) || ids[slot.AttemptID] || questions[slot.Question.ID] {
			t.Fatalf("invalid or duplicate generated slot: %+v", slot)
		}
		ids[slot.AttemptID] = true
		questions[slot.Question.ID] = true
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

func TestNewExamValidation(t *testing.T) {
	tests := []struct {
		name string
		edit func([]trainer.ExamQuestion) []trainer.ExamQuestion
	}{
		{"too few", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { return s[:19] }},
		{"too many", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { return append(s, s[0]) }},
		{"duplicate question", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[1].Question = s[0].Question; return s }},
		{"duplicate attempt", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[1].AttemptID = s[0].AttemptID; return s }},
		{"empty attempt", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].AttemptID = ""; return s }},
		{"mixed bank", func(s []trainer.ExamQuestion) []trainer.ExamQuestion {
			s[0].Question.BankVersionID = "bank-2"
			return s
		}},
		{"missing question ID", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].Question.ID = ""; return s }},
		{"missing topic", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].Question.TopicID = ""; return s }},
		{"invalid position", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].Question.Position = 0; return s }},
		{"too few options", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].Question.OptionCount = 1; return s }},
		{"too many options", func(s []trainer.ExamQuestion) []trainer.ExamQuestion { s[0].Question.OptionCount = 6; return s }},
		{"invalid solution", func(s []trainer.ExamQuestion) []trainer.ExamQuestion {
			s[0].Question.CorrectAnswerPosition = 4
			return s
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trainer.NewExam("exam", tt.edit(ticket()), start)
			if !errors.Is(err, trainer.ErrInvalid) {
				t.Fatalf("got %v, want invalid input", err)
			}
		})
	}
	for _, args := range []struct {
		id string
		at time.Time
	}{{"", start}, {"exam", time.Time{}}} {
		if _, err := trainer.NewExam(args.id, ticket(), args.at); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("got %v, want invalid exam", err)
		}
	}
}

func TestExamDeadline(t *testing.T) {
	deadline := start.Add(trainer.ExamDuration)
	for _, correct := range []int{0, 17, 18, 19} {
		t.Run(fmt.Sprintf("%d correct", correct), func(t *testing.T) {
			e := newExam(t)
			for i := 0; i < correct; i++ {
				e = submit(t, e, i, 2, i%2 == 0, start.Add(time.Duration(i)*time.Second))
			}
			before := e.Summary(deadline.Add(-time.Nanosecond))
			if before.State != trainer.ExamActive || before.Score != nil || before.EndedAt != nil || before.EndReason != "" {
				t.Fatalf("before deadline: %+v", before)
			}
			want := trainer.ExamFailed
			if correct >= 18 {
				want = trainer.ExamPassed
			}
			for _, at := range []time.Time{deadline, deadline.Add(time.Hour)} {
				s := e.Summary(at)
				if s.State != want || s.EndReason != trainer.EndExpired || s.Score == nil || *s.Score != correct || s.EndedAt == nil || !s.EndedAt.Equal(deadline) || s.AnsweredCount != correct || s.WrongCount != 0 {
					t.Fatalf("at %s: %+v", at, s)
				}
				if _, _, err := e.Submit("slot-19", 2, false, at); !errors.Is(err, trainer.ErrConflict) {
					t.Fatalf("fresh answer at expiry: %v", err)
				}
				if _, err := e.Abandon(at); !errors.Is(err, trainer.ErrConflict) {
					t.Fatalf("abandon at expiry: %v", err)
				}
			}
		})
	}
	e := submit(t, newExam(t), 19, 2, false, deadline.Add(-time.Nanosecond))
	if e.Summary(deadline).CorrectCount != 1 {
		t.Fatal("answer immediately before expiry was lost")
	}
}

func TestExamCompletionAndThirdMistake(t *testing.T) {
	for _, wrong := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprintf("%d mistakes", wrong), func(t *testing.T) {
			e := newExam(t)
			// Put mistakes last so a third mistake coincides with completion.
			for i := 0; i < 20; i++ {
				answer := 2
				if i >= 20-wrong {
					answer = 1
				}
				e = submit(t, e, i, answer, true, start.Add(time.Duration(i+1)*time.Second))
			}
			s := e.Summary(start.Add(time.Hour))
			wantState, wantReason := trainer.ExamPassed, trainer.EndComplete
			if wrong == 3 {
				wantState, wantReason = trainer.ExamFailed, trainer.EndThirdMistake
			}
			if s.State != wantState || s.EndReason != wantReason || s.AnsweredCount != 20 || s.CorrectCount != 20-wrong || s.WrongCount != wrong || s.Score == nil || *s.Score != 20-wrong || !s.EndedAt.Equal(start.Add(20*time.Second)) {
				t.Fatalf("summary: %+v", s)
			}
			if _, err := e.Abandon(start.Add(time.Minute)); !errors.Is(err, trainer.ErrConflict) {
				t.Fatalf("abandon completed: %v", err)
			}
		})
	}
	e := newExam(t)
	for i := 0; i < 3; i++ {
		e = submit(t, e, i, 1, false, start.Add(time.Duration(i)*time.Second))
		if i < 2 && e.Summary(start).State != trainer.ExamActive {
			t.Fatal("ended before third mistake")
		}
	}
	if s := e.Summary(start.Add(time.Minute)); s.State != trainer.ExamFailed || s.AnsweredCount != 3 || s.EndReason != trainer.EndThirdMistake {
		t.Fatalf("third mistake: %+v", s)
	}
	if _, _, err := e.Submit("slot-03", 2, false, start.Add(time.Minute)); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("answer after third mistake: %v", err)
	}
}

func TestExamRetriesAndImmutability(t *testing.T) {
	e := newExam(t)
	initialTicket := e.Ticket()
	initialTicket[0].Question.CorrectAnswerPosition = 1
	if e.Ticket()[0].Question.CorrectAnswerPosition != 2 {
		t.Fatal("ticket accessor leaked mutable state")
	}
	for _, answer := range []int{0, 4} {
		if _, _, err := e.Submit("slot-00", answer, false, start); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("bad answer: %v", err)
		}
	}
	if _, _, err := e.Submit("slot-00", 2, false, start.Add(-time.Nanosecond)); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("early answer: %v", err)
	}
	if _, _, err := e.Submit("other-exam-slot", 2, false, start); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("outside ticket: %v", err)
	}
	next, feedback, err := e.Submit("slot-00", 2, true, start)
	if err != nil {
		t.Fatal(err)
	}
	if e.Summary(start).AnsweredCount != 0 || !feedback.Correct || !feedback.Unsure {
		t.Fatal("submission changed original or scoring")
	}
	for _, at := range []time.Time{start, start.Add(trainer.ExamDuration), start.Add(24 * time.Hour)} {
		replayed, got, err := next.Submit("slot-00", 2, true, at)
		if err != nil || !reflect.DeepEqual(got, feedback) || len(replayed.Attempts()) != 1 {
			t.Fatalf("replay: %+v, %v", got, err)
		}
		for _, changed := range []struct {
			answer int
			unsure bool
		}{{1, true}, {2, false}} {
			if _, _, err := next.Submit("slot-00", changed.answer, changed.unsure, at); !errors.Is(err, trainer.ErrConflict) {
				t.Fatalf("changed replay: %v", err)
			}
		}
	}
	attempts := next.Attempts()
	attempts[0].Feedback.Correct = false
	if next.Summary(start).CorrectCount != 1 {
		t.Fatal("attempt accessor leaked mutable state")
	}
	tk := ticket()
	created, err := trainer.NewExam("exam", tk, start)
	if err != nil {
		t.Fatal(err)
	}
	tk[0].AttemptID = "changed"
	if created.Ticket()[0].AttemptID != "slot-00" {
		t.Fatal("constructor retained mutable ticket")
	}
}

func TestAbandonAndReview(t *testing.T) {
	e := newExam(t)
	if _, err := e.Review(start); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("active review: %v", err)
	}
	if _, err := e.Abandon(start.Add(-time.Second)); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("early abandonment: %v", err)
	}
	// Submit out of ticket order. Correct/unsure and wrong/unsure each appear once.
	e = submit(t, e, 9, 1, true, start)
	e = submit(t, e, 2, 2, true, start.Add(time.Second))
	e = submit(t, e, 1, 1, false, start.Add(2*time.Second))
	e = submit(t, e, 0, 2, false, start.Add(3*time.Second))
	abandoned, err := e.Abandon(start.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if e.Summary(start.Add(time.Minute)).State != trainer.ExamActive {
		t.Fatal("abandonment mutated original")
	}
	s := abandoned.Summary(start.Add(time.Hour))
	if s.State != trainer.ExamAbandoned || s.EndReason != trainer.EndAbandoned || s.Score == nil || *s.Score != 2 || s.WrongCount != 2 || s.AnsweredCount != 4 || !s.EndedAt.Equal(start.Add(time.Minute)) {
		t.Fatalf("abandoned: %+v", s)
	}
	retry, err := abandoned.Abandon(start.Add(time.Hour))
	if err != nil || !reflect.DeepEqual(retry.Summary(start), abandoned.Summary(start)) {
		t.Fatalf("abandon retry: %v", err)
	}
	if _, _, err := abandoned.Submit("slot-03", 2, false, start.Add(time.Minute)); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("answer after abandon: %v", err)
	}
	if _, _, err := abandoned.Submit("slot-02", 2, true, start.Add(time.Hour)); err != nil {
		t.Fatalf("retry after abandon: %v", err)
	}
	items, err := abandoned.Review(start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var positions []int
	for _, item := range items {
		positions = append(positions, item.Position)
	}
	if !reflect.DeepEqual(positions, []int{2, 3, 10}) {
		t.Fatalf("review order/filter: %v", positions)
	}
	empty, err := newExam(t).Review(start.Add(trainer.ExamDuration))
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty expired review: %v %v", empty, err)
	}
}

func TestExamStatusEffectiveExpiry(t *testing.T) {
	m := newMemory()
	status, err := service().ExamStatus(context.Background(), m, accountOwner)
	if err != nil || status.ActiveExam == nil || status.LastEndedExam != nil || len(m.changes) != 0 {
		t.Fatalf("active status: %+v %v", status, err)
	}
	m.now = start.Add(trainer.ExamDuration)
	status, err = service().ExamStatus(context.Background(), m, accountOwner)
	if err != nil || status.ActiveExam != nil || status.LastEndedExam == nil || status.LastEndedExam.EndReason != trainer.EndExpired || len(m.changes) != 1 {
		t.Fatalf("effective expiry status: %+v %v", status, err)
	}
	if _, err := service().ExamStatus(context.Background(), m, accountOwner); err != nil || len(m.changes) != 1 {
		t.Fatalf("status expiry wrote twice: %v", err)
	}
	status, err = service().ExamStatus(context.Background(), m, trainer.Owner{AccountID: "different"})
	if err != nil || status.ActiveExam != nil || status.LastEndedExam != nil {
		t.Fatalf("different owner status: %+v %v", status, err)
	}
}

func TestStartServiceFailures(t *testing.T) {
	for _, stage := range []string{"lock-owner", "lock-active", "now", "catalog", "insert-exam"} {
		t.Run(stage, func(t *testing.T) {
			m := newMemory()
			m.exams = make(map[string]trainer.ExamSnapshot)
			m.failAt = stage
			if _, err := service().StartExam(context.Background(), m, accountOwner); !errors.Is(err, storageFailure) || m.inserts != 0 {
				t.Fatalf("%s: %v", stage, err)
			}
		})
	}
	for _, count := range []int{0, 19} {
		m := newMemory()
		m.catalog = dataCatalog(count)
		m.exams = make(map[string]trainer.ExamSnapshot)
		if _, err := service().StartExam(context.Background(), m, accountOwner); !errors.Is(err, trainer.ErrInvalid) || m.inserts != 0 {
			t.Fatalf("%d eligible questions: %v", count, err)
		}
	}
	// Duplicate generated slot IDs are rejected before inserting the ticket.
	m := newMemory()
	m.exams = make(map[string]trainer.ExamSnapshot)
	s := trainer.NewTestService(func() string { return "same-id" }, func(int) int { return 0 })
	if _, err := s.StartExam(context.Background(), m, accountOwner); !errors.Is(err, trainer.ErrInvalidState) || m.inserts != 0 {
		t.Fatalf("bad ID generator: %v", err)
	}
}

func TestSelectQuestions(t *testing.T) {
	questions := catalog(30)
	original := append([]trainer.Question(nil), questions...)
	calls := 0
	selected, err := trainer.SelectQuestions(questions, func(n int) int {
		if n != 30-calls {
			t.Fatalf("random bound: got %d, want %d", n, 30-calls)
		}
		calls++
		return n - 1
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 20 || calls != 20 || selected[0].ID != questions[29].ID || selected[1].ID != questions[0].ID {
		t.Fatalf("selection: %+v (%d calls)", selected, calls)
	}
	seen := make(map[string]bool)
	for _, q := range selected {
		if seen[q.ID] {
			t.Fatalf("duplicate selection %s", q.ID)
		}
		seen[q.ID] = true
	}
	if !reflect.DeepEqual(questions, original) {
		t.Fatal("selection mutated catalog")
	}
	again, err := trainer.SelectQuestions(questions, func(n int) int { return n - 1 })
	if err != nil || !reflect.DeepEqual(selected, again) {
		t.Fatal("controlled selection was not deterministic")
	}
	selected[0].ID = "changed"
	if !reflect.DeepEqual(questions, original) {
		t.Fatal("selection shared mutable storage")
	}
	for _, n := range []int{19, 20} {
		_, err := trainer.SelectQuestions(catalog(n), func(int) int { return 0 })
		if (n == 19 && !errors.Is(err, trainer.ErrInvalid)) || (n == 20 && err != nil) {
			t.Fatalf("%d questions: %v", n, err)
		}
	}
	for _, random := range []func(int) int{nil, func(int) int { return -1 }, func(n int) int { return n }} {
		if _, err := trainer.SelectQuestions(questions, random); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("invalid random: %v", err)
		}
	}
	questions[1] = questions[0]
	if _, err := trainer.SelectQuestions(questions, func(int) int { return 0 }); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("duplicate catalog: %v", err)
	}
}
