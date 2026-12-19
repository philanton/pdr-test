package trainer_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/philanton/pdr-test/internal/trainer"
)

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
