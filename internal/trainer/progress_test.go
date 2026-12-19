package trainer_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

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

func TestProgressLatestAcrossExamAndPractice(t *testing.T) {
	questions := catalog(5)
	e := newExam(t)
	e = submit(t, e, 0, 2, false, start)
	e = submit(t, e, 1, 1, false, start)
	e = submit(t, e, 2, 2, true, start)
	e = submit(t, e, 3, 1, true, start)
	history := e.Attempts()
	// A later practice answer replaces q0. A newer exam slot with no submission
	// contributes nothing and cannot erase either its result or the practice result.
	a := practice(t, questions[0], "practice-new", 1, false, start.Add(time.Minute))
	history = append(history, a.Attempt)
	history = append(history, newExam(t).Attempts()...)
	view, err := trainer.ProgressFor(questions, history)
	if err != nil {
		t.Fatal(err)
	}
	want := trainer.Progress{CorrectUnsure: 1, WrongUnsure: 1, Wrong: 2, Unanswered: 1, Total: 5}
	if view.Progress != want {
		t.Fatalf("progress: %+v, want %+v", view.Progress, want)
	}
	if id, ok := view.EntryQuestion(); !ok || id != questions[4].ID {
		t.Fatalf("entry: %q %v", id, ok)
	}
	// A newer exam answer replaces a practice result in the other direction.
	e = submit(t, newExam(t), 0, 2, false, start.Add(2*time.Minute))
	history = append(history, e.Attempts()...)
	view, err = trainer.ProgressFor(questions, history)
	if err != nil || view.Questions[0].LatestResult != trainer.ResultCorrect {
		t.Fatalf("exam after practice: %+v %v", view, err)
	}
	// A retry returns old feedback, while current progress keeps the newer exam.
	retry, replay, err := trainer.SubmitPractice("account-1", questions[0], trainer.PracticeSubmission{ID: a.Attempt.ID, QuestionID: a.Attempt.QuestionID, AnswerPosition: 1}, &a, start.Add(time.Hour))
	if err != nil || !replay || retry.Attempt.Feedback.Correct {
		t.Fatalf("old retry feedback: %+v %v", retry, err)
	}
	replayed, err := trainer.ProgressFor(questions, append(history, retry.Attempt))
	if err != nil || !reflect.DeepEqual(view, replayed) {
		t.Fatalf("retry replaced latest progress: %+v %v", replayed, err)
	}
}

func TestProgressTieBreakAndQuestionVersions(t *testing.T) {
	questions := catalog(2)
	first := practice(t, questions[0], "attempt-a", 1, false, start)
	last := practice(t, questions[0], "attempt-z", 2, true, start)
	older := practice(t, questions[0], "attempt-zz", 1, true, start.Add(-time.Second))
	otherVersion := questions[1]
	otherVersion.ID, otherVersion.BankVersionID = "other-version-question", "bank-2"
	other := practice(t, otherVersion, "attempt-other", 2, false, start.Add(time.Hour))
	history := []trainer.Attempt{last.Attempt, older.Attempt, other.Attempt, first.Attempt}
	for i := 0; i < 2; i++ {
		view, err := trainer.ProgressFor(questions, history)
		if err != nil {
			t.Fatal(err)
		}
		if view.Questions[0].LatestResult != trainer.ResultCorrectUnsure || view.Questions[1].LatestResult != trainer.ResultUnanswered || view.Progress.Total != 2 {
			t.Fatalf("tie/version projection: %+v", view)
		}
		slices.Reverse(history)
	}
}

func TestTopicProgressAndEntry(t *testing.T) {
	questions := catalog(5)
	questions[4].TopicID = "topic-2"
	// Different-sized topics must contribute counts, never averaged percentages.
	a := practice(t, questions[4], "practice", 2, false, start)
	slices.Reverse(questions)
	view, err := trainer.TopicProgress("topic-1", questions, []trainer.Attempt{a.Attempt})
	if err != nil {
		t.Fatal(err)
	}
	if view.Progress != (trainer.Progress{Unanswered: 4, Total: 4}) || view.Questions[0].Position != 1 || view.Questions[3].Position != 4 {
		t.Fatalf("topic projection: %+v", view)
	}
	if id, ok := view.EntryQuestion(); !ok || id != "q-000" {
		t.Fatalf("unanswered entry: %q %v", id, ok)
	}
	overall, err := trainer.ProgressFor(questions, []trainer.Attempt{a.Attempt})
	if err != nil || overall.Progress != (trainer.Progress{Correct: 1, Unanswered: 4, Total: 5}) {
		t.Fatalf("overall: %+v %v", overall, err)
	}
	answered, err := trainer.TopicProgress("topic-2", questions, []trainer.Attempt{a.Attempt})
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := answered.EntryQuestion(); !ok || id != "q-004" {
		t.Fatalf("all answered entry: %q %v", id, ok)
	}
	empty, err := trainer.TopicProgress("empty-topic", questions, nil)
	if err != nil || empty.Progress != (trainer.Progress{}) || len(empty.Questions) != 0 {
		t.Fatalf("empty topic: %+v %v", empty, err)
	}
	if _, ok := empty.EntryQuestion(); ok {
		t.Fatal("empty topic has entry question")
	}
	if _, err := trainer.TopicProgress("", questions, nil); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("missing topic: %v", err)
	}
}

func TestProgressRejectsInvalidHistory(t *testing.T) {
	questions := catalog(1)
	a := practice(t, questions[0], "practice", 2, false, start).Attempt
	for _, edit := range []func(*trainer.Attempt){
		func(a *trainer.Attempt) { a.ID = "" },
		func(a *trainer.Attempt) { a.Feedback.SubmittedAt = time.Time{} },
		func(a *trainer.Attempt) { a.Feedback.Correct = false },
		func(a *trainer.Attempt) { a.Feedback.AnswerPosition = 4 },
		func(a *trainer.Attempt) { a.Feedback.CorrectAnswerPosition = 1 },
	} {
		invalid := a
		edit(&invalid)
		if _, err := trainer.ProgressFor(questions, []trainer.Attempt{invalid}); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("invalid history: %v", err)
		}
	}
	if _, err := trainer.ProgressFor(append(questions, questions...), nil); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("invalid catalog: %v", err)
	}
	view, err := trainer.ProgressFor(nil, nil)
	if err != nil || view.Progress != (trainer.Progress{}) {
		t.Fatalf("empty bank: %+v %v", view, err)
	}
}
