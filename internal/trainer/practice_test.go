package trainer_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

func practice(t *testing.T, q trainer.Question, id string, answer int, unsure bool, at time.Time) trainer.PracticeAttempt {
	t.Helper()
	a, replay, err := trainer.SubmitPractice("account-1", q, trainer.PracticeSubmission{
		ID: id, QuestionID: q.ID, AnswerPosition: answer, Unsure: unsure,
	}, nil, at)
	if err != nil || replay {
		t.Fatalf("practice submission: replay=%v, err=%v", replay, err)
	}
	return a
}

func TestPracticeScoringAndRetries(t *testing.T) {
	q := catalog(1)[0]
	for _, answer := range []int{1, 2} {
		for _, unsure := range []bool{false, true} {
			a := practice(t, q, "practice-1", answer, unsure, start)
			if a.Attempt.Feedback.Correct != (answer == 2) || a.Attempt.Feedback.Unsure != unsure {
				t.Fatalf("feedback: %+v", a)
			}
			req := trainer.PracticeSubmission{ID: a.Attempt.ID, QuestionID: q.ID, AnswerPosition: answer, Unsure: unsure}
			retry, replay, err := trainer.SubmitPractice("account-1", q, req, &a, start.Add(time.Hour))
			if err != nil || !replay || !reflect.DeepEqual(retry, a) {
				t.Fatalf("exact retry: %+v %v %v", retry, replay, err)
			}
			for _, edit := range []func(*trainer.PracticeSubmission){
				func(r *trainer.PracticeSubmission) { r.AnswerPosition = 3 },
				func(r *trainer.PracticeSubmission) { r.Unsure = !r.Unsure },
				func(r *trainer.PracticeSubmission) { r.QuestionID = "other-question" },
			} {
				changed := req
				edit(&changed)
				if _, _, err := trainer.SubmitPractice("account-1", q, changed, &a, start); !errors.Is(err, trainer.ErrConflict) {
					t.Fatalf("changed retry: %v", err)
				}
			}
			if _, _, err := trainer.SubmitPractice("another-account", q, req, &a, start); !errors.Is(err, trainer.ErrNotFound) {
				t.Fatalf("inaccessible ID: %v", err)
			}
		}
	}
}

func TestPracticeValidation(t *testing.T) {
	q := catalog(1)[0]
	valid := trainer.PracticeSubmission{ID: "attempt-1", QuestionID: q.ID, AnswerPosition: 2}
	for _, edit := range []func(*trainer.PracticeSubmission){
		func(r *trainer.PracticeSubmission) { r.ID = "" },
		func(r *trainer.PracticeSubmission) { r.QuestionID = "" },
		func(r *trainer.PracticeSubmission) { r.QuestionID = "other-question" },
		func(r *trainer.PracticeSubmission) { r.AnswerPosition = 0 },
		func(r *trainer.PracticeSubmission) { r.AnswerPosition = 4 },
	} {
		req := valid
		edit(&req)
		if _, _, err := trainer.SubmitPractice("account-1", q, req, nil, start); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("invalid submission: %v", err)
		}
	}
	if _, _, err := trainer.SubmitPractice("", q, valid, nil, start); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("missing account: %v", err)
	}
	if _, _, err := trainer.SubmitPractice("account-1", q, valid, nil, time.Time{}); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("missing time: %v", err)
	}
	invalidQuestion := q
	invalidQuestion.OptionCount = 0
	if _, _, err := trainer.SubmitPractice("account-1", invalidQuestion, valid, nil, start); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("invalid question: %v", err)
	}
	a := practice(t, q, "another-id", 2, false, start)
	if _, _, err := trainer.SubmitPractice("account-1", q, valid, &a, start); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("wrong existing ID: %v", err)
	}
}
