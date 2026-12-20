package trainer

import (
	"context"
	"fmt"
	"time"
)

type ExpiryStore interface {
	// LockDueExams claims at most limit unfinished, due exams and holds their
	// row locks through commit (PostgreSQL uses SKIP LOCKED). Use fresh database
	// time for eligibility. Trainer rechecks snapshots and time after locking.
	LockDueExams(context.Context, int) ([]ExamSnapshot, error)
	Now(context.Context) (time.Time, error)
	SaveExam(context.Context, string, ExamChange) error
}

func (s Service) ExpireExams(ctx context.Context, store ExpiryStore, limit int) (int, error) {
	if limit <= 0 {
		return 0, fmt.Errorf("expiry batch limit: must be positive: %w", ErrInvalid)
	}
	exams, err := store.LockDueExams(ctx, limit)
	if err != nil {
		return 0, fmt.Errorf("claim due exams: %w", err)
	}
	if len(exams) > limit {
		return 0, fmt.Errorf("expiry batch exceeds limit: %w", ErrInvalidState)
	}
	count := 0
	for _, snapshot := range exams {
		exam, err := restoreExam(snapshot)
		if err != nil {
			return 0, err
		}
		now, err := store.Now(ctx)
		if err != nil {
			return 0, fmt.Errorf("sample expiry time after locks: %w", err)
		}
		if now.IsZero() || now.Before(snapshot.StartedAt) {
			return 0, fmt.Errorf("expiry clock precedes exam start: %w", ErrInvalidState)
		}
		summary := exam.Summary(now)
		if snapshot.End != nil || summary.State == ExamActive {
			continue
		}
		if err := saveEffectiveEnd(ctx, store, snapshot, summary); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}
