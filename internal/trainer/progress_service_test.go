package trainer_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/philanton/pdr-test/internal/trainer"
)

func (m *memoryStore) SubmittedAnswers(ctx context.Context, accountID, bankID, topicID string) ([]trainer.Attempt, error) {
	if err := m.call(ctx, "history"); err != nil {
		return nil, err
	}
	if accountID != "account-1" {
		return nil, nil
	}
	m.lastHistoryTopic = topicID
	var attempts []trainer.Attempt
	for _, a := range m.history {
		attempts = append(attempts, a)
	}
	// The fake joins exam ownership and immutable questions just as the storage
	// adapter must; blank slots do not yield history rows.
	for _, exam := range m.exams {
		if exam.Owner.AccountID != accountID || exam.BankVersionID != bankID {
			continue
		}
		for _, slot := range exam.Slots {
			if slot.Answer != nil {
				attempts = append(attempts, persistedAttempt(slot.AttemptID, slot.Question.Question, *slot.Answer))
			}
		}
	}
	for _, record := range m.practice {
		if record.AccountID != accountID {
			continue
		}
		for _, q := range m.catalog.Questions {
			if q.Question.ID == record.QuestionID && q.Question.BankVersionID == bankID {
				attempts = append(attempts, persistedAttempt(record.ID, q.Question, record.Answer))
			}
		}
	}
	if topicID != "" {
		ids := make(map[string]bool)
		for _, q := range m.catalog.Questions {
			if q.Question.TopicID == topicID {
				ids[q.Question.ID] = true
			}
		}
		attempts = slices.DeleteFunc(attempts, func(a trainer.Attempt) bool { return !ids[a.QuestionID] })
	}
	return attempts, nil
}

func persistedAttempt(id string, q trainer.Question, answer trainer.Answer) trainer.Attempt {
	return trainer.Attempt{ID: id, QuestionID: q.ID, Feedback: trainer.Feedback{
		AnswerPosition: answer.AnswerPosition, CorrectAnswerPosition: q.CorrectAnswerPosition,
		Correct: answer.AnswerPosition == q.CorrectAnswerPosition, Unsure: answer.Unsure, SubmittedAt: answer.SubmittedAt,
	}}
}

func TestProgressServiceBatchedCurrentCatalog(t *testing.T) {
	m := newMemory()
	m.catalog = dataCatalog(357)
	m.catalog.Topics = append(m.catalog.Topics, trainer.Topic{ID: "empty-topic", Number: 2})
	serviceSubmit(t, m, 0, 2, true)
	serviceSubmit(t, m, 1, 1, false)
	// The imported exam remains account-owned independently of an old session.
	imported := snapshot()
	imported.ID = "imported-exam"
	imported.Slots[2].Answer = &trainer.Answer{AnswerPosition: 1, Unsure: true, SubmittedAt: start}
	imported.End = &trainer.ExamEnd{EndedAt: start, Abandoned: true}
	m.exams[imported.ID] = imported
	slices.Reverse(m.catalog.Questions)
	m.calls = nil
	view, err := service().TopicQuestions(context.Background(), m, "account-1", "topic-1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m.calls, []string{"catalog", "history"}) || m.lastHistoryTopic != "topic-1" || len(view.Questions) != 357 || view.Questions[0].Position != 1 || view.Questions[356].Position != 357 || view.Progress.CorrectUnsure != 1 || view.Progress.Wrong != 1 || view.Progress.WrongUnsure != 1 || view.Progress.Unanswered != 354 {
		t.Fatalf("topic batch: %+v calls=%v", view.Progress, m.calls)
	}
	m.calls = nil
	topics, err := service().Topics(context.Background(), m, "account-1")
	if err != nil || topics.Progress != view.Progress || len(topics.Topics) != 2 || topics.Topics[1].Progress.Total != 0 || !reflect.DeepEqual(m.calls, []string{"catalog", "history"}) {
		t.Fatalf("topics: %+v %v calls=%v", topics, err, m.calls)
	}
	detail, err := service().TopicQuestion(context.Background(), m, "account-1", "topic-1", "q-000")
	if err != nil || detail.LatestResult != trainer.ResultCorrectUnsure || detail.Question.ID != "q-000" {
		t.Fatalf("practice revisit: %+v %v", detail, err)
	}
	other, err := service().TopicQuestion(context.Background(), m, "other-account", "topic-1", "q-000")
	if err != nil || other.LatestResult != trainer.ResultUnanswered {
		t.Fatalf("other account: %+v %v", other, err)
	}
	empty, err := service().TopicQuestions(context.Background(), m, "account-1", "empty-topic")
	if err != nil || empty.Progress.Total != 0 || len(empty.Questions) != 0 {
		t.Fatalf("empty topic: %+v %v", empty, err)
	}
}

func TestProgressServiceErrors(t *testing.T) {
	for _, stage := range []string{"catalog", "history"} {
		m := newMemory()
		m.failAt = stage
		if _, err := service().Topics(context.Background(), m, "account-1"); !errors.Is(err, storageFailure) {
			t.Fatalf("%s: %v", stage, err)
		}
	}
	m := newMemory()
	if _, err := service().Topics(context.Background(), m, ""); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("missing account: %v", err)
	}
	if _, err := service().TopicQuestions(context.Background(), m, "account-1", "missing"); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("missing topic: %v", err)
	}
	if _, err := service().TopicQuestion(context.Background(), m, "account-1", "wrong-topic", "q-000"); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("wrong topic: %v", err)
	}
	m.history = []trainer.Attempt{{ID: "unsubmitted", QuestionID: "q-000"}}
	if _, err := service().Topics(context.Background(), m, "account-1"); !errors.Is(err, trainer.ErrInvalidState) {
		t.Fatalf("bad stored history: %v", err)
	}
	for name, edit := range map[string]func(*trainer.Catalog){
		"missing bank":       func(c *trainer.Catalog) { c.BankVersionID = "" },
		"unknown topic":      func(c *trainer.Catalog) { c.Questions[0].Question.TopicID = "missing" },
		"wrong bank":         func(c *trainer.Catalog) { c.Questions[0].Question.BankVersionID = "other" },
		"duplicate question": func(c *trainer.Catalog) { c.Questions[1] = c.Questions[0] },
		"duplicate position": func(c *trainer.Catalog) { c.Questions[1].Question.Position = 1 },
		"bad topic number":   func(c *trainer.Catalog) { c.Topics[0].Number = 0 },
		"duplicate topic":    func(c *trainer.Catalog) { c.Topics = append(c.Topics, c.Topics[0]) },
		"bad content":        func(c *trainer.Catalog) { c.Questions[0].Content.Options = nil },
	} {
		t.Run(name, func(t *testing.T) {
			m := newMemory()
			edit(&m.catalog)
			if _, err := service().Topics(context.Background(), m, "account-1"); !errors.Is(err, trainer.ErrInvalidState) {
				t.Fatalf("invalid catalog: %v", err)
			}
		})
	}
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
	s := trainer.Service{NewID: func() string { return "same-id" }, IntN: func(int) int { return 0 }}
	if _, err := s.StartExam(context.Background(), m, accountOwner); !errors.Is(err, trainer.ErrInvalidState) || m.inserts != 0 {
		t.Fatalf("bad ID generator: %v", err)
	}
}
