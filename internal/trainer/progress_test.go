package trainer_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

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
