package trainer

import (
	"context"
	"errors"
	"fmt"
)

type ExamStatus struct {
	ActiveExam    *ExamSummary
	LastEndedExam *ExamSummary
}

// ExamStatus returns effective owner state, materializing overdue expiry before
// querying the latest result. App can use this in a transaction with auth without
// inspecting an exam aggregate or making trainer persistence decisions.
func (s Service) ExamStatus(ctx context.Context, store ExamStatusStore, owner Owner) (ExamStatus, error) {
	if err := owner.validate(); err != nil {
		return ExamStatus{}, err
	}
	if err := store.LockOwner(ctx, owner); err != nil {
		return ExamStatus{}, fmt.Errorf("lock exam owner: %w", err)
	}
	status := ExamStatus{}
	active, err := store.LockActiveExam(ctx, owner)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ExamStatus{}, fmt.Errorf("load active exam: %w", err)
	}
	if err == nil {
		if active.Owner != owner {
			return ExamStatus{}, ErrNotFound
		}
		if active.End != nil {
			return ExamStatus{}, fmt.Errorf("active lookup returned ended exam: %w", ErrInvalidState)
		}
		exam, err := restoreExam(active)
		if err != nil {
			return ExamStatus{}, err
		}
		now, err := store.Now(ctx)
		if err != nil {
			return ExamStatus{}, fmt.Errorf("sample active exam time after locks: %w", err)
		}
		if now.IsZero() || now.Before(active.StartedAt) {
			return ExamStatus{}, fmt.Errorf("status clock precedes exam start: %w", ErrInvalidState)
		}
		summary := exam.Summary(now)
		if summary.State == ExamActive {
			status.ActiveExam = &summary
		} else if err := saveEffectiveEnd(ctx, store, active, summary); err != nil {
			return ExamStatus{}, err
		}
	}
	last, err := store.LockLatestEndedExam(ctx, owner)
	if errors.Is(err, ErrNotFound) {
		return status, nil
	}
	if err != nil {
		return ExamStatus{}, fmt.Errorf("load latest exam result: %w", err)
	}
	if last.Owner != owner {
		return ExamStatus{}, ErrNotFound
	}
	if last.End == nil {
		return ExamStatus{}, fmt.Errorf("latest result has no saved end: %w", ErrInvalidState)
	}
	exam, err := restoreExam(last)
	if err != nil {
		return ExamStatus{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return ExamStatus{}, fmt.Errorf("sample latest result time after lock: %w", err)
	}
	if now.Before(last.End.EndedAt) {
		return ExamStatus{}, fmt.Errorf("status clock precedes exam end: %w", ErrInvalidState)
	}
	summary := exam.Summary(now)
	status.LastEndedExam = &summary
	return status, nil
}
