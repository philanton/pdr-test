package trainer_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/trainer"
)

func (m *memoryStore) LockPractice(ctx context.Context, accountID, id string) (*trainer.PracticeSnapshot, error) {
	if err := m.call(ctx, "lock-practice"); err != nil {
		return nil, err
	}
	m.locked = true
	if m.afterLock != nil {
		m.afterLock()
	}
	if saved, exists := m.practice[id]; exists {
		if saved.AccountID != accountID {
			return nil, trainer.ErrNotFound
		}
		return &saved, nil
	}
	for _, exam := range m.exams {
		for _, slot := range exam.Slots {
			if slot.AttemptID == id {
				return nil, trainer.ErrNotFound
			}
		}
	}
	return nil, nil
}

func (m *memoryStore) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	if err := m.call(ctx, "question-version"); err != nil {
		return trainer.QuestionData{}, err
	}
	for _, q := range m.catalog.Questions {
		if q.Question.ID == id {
			return q, nil
		}
	}
	return trainer.QuestionData{}, trainer.ErrNotFound
}

func (m *memoryStore) InsertPractice(ctx context.Context, snapshot trainer.PracticeSnapshot) error {
	if err := m.call(ctx, "insert-practice"); err != nil {
		return err
	}
	if !m.locked {
		return errors.New("practice insert without ID lock")
	}
	if _, exists := m.practice[snapshot.ID]; exists {
		return trainer.ErrConflict
	}
	m.practice[snapshot.ID] = snapshot
	m.practiceInserts++
	return nil
}

func practiceCmd(id string, answer int, unsure bool) trainer.SubmitPracticeAnswerCommand {
	return trainer.SubmitPracticeAnswerCommand{AccountID: "account-1", PracticeSubmission: trainer.PracticeSubmission{ID: id, QuestionID: "q-000", AnswerPosition: answer, Unsure: unsure}}
}

func submitPracticeService(t *testing.T, m *memoryStore, cmd trainer.SubmitPracticeAnswerCommand) trainer.PracticeAnswerResult {
	t.Helper()
	m.locked = false
	result, err := service().SubmitPracticeAnswer(context.Background(), m, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPracticeServiceRetriesReturnOriginalFeedbackAndCurrentProgress(t *testing.T) {
	m := newMemory()
	first := submitPracticeService(t, m, practiceCmd("practice-1", 1, false))
	if first.Replay || first.Feedback.Correct || first.LatestResult != trainer.ResultWrong || m.practiceInserts != 1 {
		t.Fatalf("first answer: %+v", first)
	}
	m.now = start.Add(time.Minute)
	serviceSubmit(t, m, 0, 2, true)
	retry := submitPracticeService(t, m, practiceCmd("practice-1", 1, false))
	if !retry.Replay || retry.Feedback.Correct || retry.LatestResult != trainer.ResultCorrectUnsure || retry.OverallProgress.CorrectUnsure != 1 || !reflect.DeepEqual(retry.Feedback, first.Feedback) || m.practiceInserts != 1 {
		t.Fatalf("replay after exam answer: %+v", retry)
	}
	m.now = start.Add(2 * time.Minute)
	second := submitPracticeService(t, m, practiceCmd("practice-2", 1, true))
	if second.Replay || second.LatestResult != trainer.ResultWrongUnsure || second.TopicProgress.WrongUnsure != 1 || second.TopicProgress.Unanswered != 24 {
		t.Fatalf("new intentional answer: %+v", second)
	}
	m.calls = nil
	retry = submitPracticeService(t, m, practiceCmd("practice-1", 1, false))
	if !retry.Replay || retry.Feedback.Unsure || retry.LatestResult != trainer.ResultWrongUnsure || m.practiceInserts != 2 || !reflect.DeepEqual(m.calls, []string{"lock-practice", "catalog", "question-version", "history"}) {
		t.Fatalf("old replay/current projection: %+v calls=%v", retry, m.calls)
	}
	// Merely opening a question does not clear a result or expose the saved choice.
	revisit, err := service().TopicQuestion(context.Background(), m, "account-1", "topic-1", "q-000")
	if err != nil || revisit.LatestResult != trainer.ResultWrongUnsure || m.practiceInserts != 2 {
		t.Fatalf("revisit: %+v %v", revisit, err)
	}
	m.now = start.Add(3 * time.Minute)
	third := submitPracticeService(t, m, practiceCmd("practice-3", 2, false))
	if third.Feedback.Unsure || !third.Feedback.Correct || third.LatestResult != trainer.ResultCorrect || third.OverallProgress.Correct != 1 || m.practiceInserts != 3 {
		t.Fatalf("correct result: %+v", third)
	}
}

func TestPracticeServiceChangedReplayInaccessibleIDsAndInvalidInput(t *testing.T) {
	m := newMemory()
	submitPracticeService(t, m, practiceCmd("practice-1", 2, true))
	for _, cmd := range []trainer.SubmitPracticeAnswerCommand{practiceCmd("practice-1", 1, true), practiceCmd("practice-1", 2, false)} {
		m.calls = nil
		if _, err := service().SubmitPracticeAnswer(context.Background(), m, cmd); !errors.Is(err, trainer.ErrConflict) || m.practiceInserts != 1 || !reflect.DeepEqual(m.calls, []string{"lock-practice"}) {
			t.Fatalf("changed retry: %v calls=%v", err, m.calls)
		}
	}
	changedQuestion := practiceCmd("practice-1", 2, true)
	changedQuestion.QuestionID = "q-001"
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, changedQuestion); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("changed question: %v", err)
	}
	otherOwner := practiceCmd("practice-1", 2, true)
	otherOwner.AccountID = "other-account"
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, otherOwner); !errors.Is(err, trainer.ErrNotFound) || m.practiceInserts != 1 {
		t.Fatalf("other account: %v", err)
	}
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, practiceCmd("slot-00", 2, true)); !errors.Is(err, trainer.ErrNotFound) || m.practiceInserts != 1 {
		t.Fatalf("exam attempt ID: %v", err)
	}
	unknown := practiceCmd("new", 2, false)
	unknown.QuestionID = "unknown"
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, unknown); !errors.Is(err, trainer.ErrNotFound) || m.practiceInserts != 1 {
		t.Fatalf("unknown question: %v", err)
	}
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, practiceCmd("invalid", 0, false)); !errors.Is(err, trainer.ErrInvalid) || m.practiceInserts != 1 {
		t.Fatalf("invalid option: %v", err)
	}
	for _, cmd := range []trainer.SubmitPracticeAnswerCommand{{}, {AccountID: "account-1"}} {
		if _, err := service().SubmitPracticeAnswer(context.Background(), m, cmd); !errors.Is(err, trainer.ErrInvalid) {
			t.Fatalf("missing input: %v", err)
		}
	}
}

func TestPracticeServiceUsesAfterLockTimeAndPreservesContext(t *testing.T) {
	m := newMemory()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.wantContext = ctx
	m.afterLock = func() { m.now = start.Add(time.Minute) }
	result, err := service().SubmitPracticeAnswer(ctx, m, practiceCmd("practice-1", 2, false))
	if err != nil || !result.Feedback.SubmittedAt.Equal(start.Add(time.Minute)) || !reflect.DeepEqual(m.calls, []string{"lock-practice", "catalog", "now", "insert-practice", "history"}) {
		t.Fatalf("clock/context: %+v %v calls=%v", result, err, m.calls)
	}
	cancel()
	if _, err := service().SubmitPracticeAnswer(ctx, m, practiceCmd("practice-2", 2, false)); !errors.Is(err, context.Canceled) || m.practiceInserts != 1 {
		t.Fatalf("canceled submission: %v", err)
	}
}

func TestPracticeServiceFailuresDoNotReturnAcceptedFeedback(t *testing.T) {
	for _, stage := range []string{"lock-practice", "catalog", "now", "insert-practice", "history"} {
		t.Run(stage, func(t *testing.T) {
			m := newMemory()
			m.failAt = stage
			result, err := service().SubmitPracticeAnswer(context.Background(), m, practiceCmd("practice-1", 2, false))
			if !errors.Is(err, storageFailure) || result.Feedback != (trainer.Feedback{}) {
				t.Fatalf("%s: result=%+v err=%v", stage, result, err)
			}
			if stage != "history" && m.practiceInserts != 0 {
				t.Fatal("write before failing dependency")
			}
			// A history-read failure after insertion requires the application to
			// roll back its shared transaction; this fake has no commit mechanism.
		})
	}
	m := newMemory()
	submitPracticeService(t, m, practiceCmd("practice-1", 2, false))
	m.failAt = "question-version"
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, practiceCmd("practice-1", 2, false)); !errors.Is(err, storageFailure) || m.practiceInserts != 1 {
		t.Fatalf("reload question failure: %v", err)
	}
	m.failAt = ""
	saved := m.practice["practice-1"]
	saved.Answer.SubmittedAt = time.Time{}
	m.practice[saved.ID] = saved
	if _, err := service().SubmitPracticeAnswer(context.Background(), m, practiceCmd("practice-1", 2, false)); !errors.Is(err, trainer.ErrInvalidState) || m.practiceInserts != 1 {
		t.Fatalf("corrupt saved practice: %v", err)
	}
}
