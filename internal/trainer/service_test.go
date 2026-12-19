package trainer_test

import (
	"context"
	"errors"
	"fmt"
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

var start = time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC)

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

func (m *memoryStore) Now(ctx context.Context) (time.Time, error) {
	if err := m.call(ctx, "now"); err != nil {
		return time.Time{}, err
	}
	if !m.locked && !m.ownerLocked {
		return time.Time{}, errors.New("time was sampled before lock")
	}
	return m.now, nil
}

func service() trainer.Service {
	seq := 0
	return trainer.Service{NewID: func() string { seq++; return fmt.Sprintf("new-%03d", seq) }, IntN: func(n int) int { return n - 1 }}
}
