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
