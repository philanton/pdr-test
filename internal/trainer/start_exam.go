package trainer

import (
	"context"
	"errors"
	"fmt"
)

type StartExamResult struct {
	Exam    ExamView
	Created bool
}

func (s Service) StartExam(ctx context.Context, store ExamStartStore, owner Owner) (StartExamResult, error) {
	if err := owner.validate(); err != nil {
		return StartExamResult{}, err
	}
	if err := store.LockOwner(ctx, owner); err != nil {
		return StartExamResult{}, fmt.Errorf("lock exam owner: %w", err)
	}
	existing, err := store.LockActiveExam(ctx, owner)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return StartExamResult{}, fmt.Errorf("lock active exam: %w", err)
	}
	if err == nil {
		if existing.Owner != owner {
			return StartExamResult{}, ErrNotFound
		}
		exam, err := restoreExam(existing)
		if err != nil {
			return StartExamResult{}, err
		}
		if existing.End != nil {
			return StartExamResult{}, fmt.Errorf("active lookup returned ended exam: %w", ErrInvalidState)
		}
		now, err := store.Now(ctx)
		if err != nil {
			return StartExamResult{}, fmt.Errorf("sample resume time after locks: %w", err)
		}
		if now.IsZero() || now.Before(existing.StartedAt) {
			return StartExamResult{}, fmt.Errorf("resume clock precedes exam start: %w", ErrInvalidState)
		}
		summary := exam.Summary(now)
		if summary.State == ExamActive {
			return StartExamResult{Exam: examView(existing, exam, now)}, nil
		}
		if err := saveEffectiveEnd(ctx, store, existing, summary); err != nil {
			return StartExamResult{}, err
		}
	}
	if s.NewID == nil || s.IntN == nil {
		return StartExamResult{}, fmt.Errorf("exam creation: supply ID generator and randomness: %w", ErrInvalid)
	}
	catalog, err := store.ActiveCatalog(ctx)
	if err != nil {
		return StartExamResult{}, fmt.Errorf("load active bank: %w", err)
	}
	if err := validateCatalogData(catalog); err != nil {
		return StartExamResult{}, err
	}
	questions := make([]Question, len(catalog.Questions))
	data := make(map[string]QuestionData, len(catalog.Questions))
	for i, q := range catalog.Questions {
		questions[i] = q.Question
		data[q.Question.ID] = q
	}
	selected, err := SelectQuestions(questions, s.IntN)
	if err != nil {
		return StartExamResult{}, err
	}
	now, err := store.Now(ctx)
	if err != nil {
		return StartExamResult{}, fmt.Errorf("sample new exam time after locks: %w", err)
	}
	snapshot := ExamSnapshot{ID: s.NewID(), Owner: owner, BankVersionID: catalog.BankVersionID, StartedAt: now,
		Slots: make([]ExamSlotSnapshot, len(selected))}
	for i, q := range selected {
		snapshot.Slots[i] = ExamSlotSnapshot{AttemptID: s.NewID(), Position: i + 1, Question: data[q.ID]}
	}
	exam, err := restoreExam(snapshot)
	if err != nil {
		return StartExamResult{}, err
	}
	if err := store.InsertExam(ctx, snapshot); err != nil {
		return StartExamResult{}, fmt.Errorf("insert exam and ticket: %w", err)
	}
	return StartExamResult{Exam: examView(snapshot, exam, now), Created: true}, nil
}
