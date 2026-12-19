package trainer_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

var start = time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC)

func catalog(n int) []trainer.Question {
	questions := make([]trainer.Question, n)
	for i := range questions {
		questions[i] = trainer.Question{ID: fmt.Sprintf("q-%03d", i), BankVersionID: "bank-1",
			TopicID: "topic-1", Position: i + 1, OptionCount: 3, CorrectAnswerPosition: 2}
	}
	return questions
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
