package app_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

func TestPracticeProgressAndOlderReplayAfterExamAnswer(t *testing.T) {
	s, d, _, ctx := fixture(t)
	seedSession(d, "account-cookie", "account-session", "account")
	if _, err := s.Topics(ctx, ""); !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("signed-out topics: %v", err)
	}
	seedSession(d, "guest-cookie", "guest-session", "")
	if _, err := s.SubmitPracticeAnswer(ctx, "guest-cookie", trainer.PracticeSubmission{ID: "guest-attempt", QuestionID: "q-01", AnswerPosition: 2}); !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("guest practice: %v", err)
	}
	exam := startExam(t, s, ctx, "account-cookie").Exam
	questionID := exam.Slots[0].Question.ID
	submission := trainer.PracticeSubmission{ID: "practice-id", QuestionID: questionID, AnswerPosition: 1, Unsure: true}
	result, err := s.SubmitPracticeAnswer(ctx, "account-cookie", submission)
	if err != nil || result.Replay || result.LatestResult != trainer.ResultWrongUnsure || result.TopicProgress.WrongUnsure != 1 || result.OverallProgress.Unanswered != 24 {
		t.Fatalf("practice: %+v %v", result, err)
	}
	before := d.data.clone()
	manifest, err := s.TopicQuestions(ctx, "account-cookie", "topic")
	if err != nil || len(manifest.Questions) != 25 || manifest.Progress.WrongUnsure != 1 || manifest.Progress.Total != 25 {
		t.Fatalf("topic manifest: %+v %v", manifest, err)
	}
	for i, question := range manifest.Questions {
		if question.Position != i+1 {
			t.Fatal("topic manifest is not in published order")
		}
	}
	detail, err := s.TopicQuestion(ctx, "account-cookie", "topic", questionID)
	if err != nil || detail.LatestResult != trainer.ResultWrongUnsure || detail.Question.ID != questionID || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("practice revisit: %+v %v", detail, err)
	}
	if _, err := s.TopicQuestion(ctx, "account-cookie", "other-topic", questionID); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("topic ownership: %v", err)
	}
	d.now = epoch.Add(time.Second)
	submit(t, s, ctx, "account-cookie", exam, 0, 2)
	before = d.data.clone()
	replay, err := s.SubmitPracticeAnswer(ctx, "account-cookie", submission)
	if err != nil || !replay.Replay || replay.Feedback != result.Feedback || replay.LatestResult != trainer.ResultCorrect || replay.OverallProgress.Correct != 1 || replay.OverallProgress.WrongUnsure != 0 || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("older retry replaced newer result: %+v %v", replay, err)
	}
	changed := submission
	changed.Unsure = false
	if _, err := s.SubmitPracticeAnswer(ctx, "account-cookie", changed); !errors.Is(err, trainer.ErrConflict) || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("changed practice replay: %v", err)
	}
	seedSession(d, "other-cookie", "other-session", "other-account")
	if _, err := s.SubmitPracticeAnswer(ctx, "other-cookie", submission); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("another account replayed private attempt: %v", err)
	}
	reserved := submission
	reserved.ID = exam.Slots[1].AttemptID
	if _, err := s.SubmitPracticeAnswer(ctx, "account-cookie", reserved); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("exam slot reused as practice ID: %v", err)
	}
	topics, err := s.Topics(ctx, "account-cookie")
	if err != nil || topics.Progress.Correct != 1 || topics.Progress.Unanswered != 24 || len(topics.Topics) != 1 {
		t.Fatalf("current progress: %+v %v", topics, err)
	}
}

func TestPracticeRollsBackAppendAndProgressFailures(t *testing.T) {
	for _, failure := range []string{"insert_practice", "history", "commit"} {
		t.Run(failure, func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			seedSession(d, "cookie", "session", "account")
			before := d.data.clone()
			if failure == "commit" {
				d.commitFailure = true
			} else {
				d.fail = failure
			}
			result, err := s.SubmitPracticeAnswer(ctx, "cookie", trainer.PracticeSubmission{ID: "attempt", QuestionID: "q-01", AnswerPosition: 2})
			if !errors.Is(err, errStorage) || result.ID != "" || result.Feedback.AnswerPosition != 0 || !reflect.DeepEqual(before, d.data) {
				t.Fatalf("failed practice leaked accepted feedback/history: %v", err)
			}
		})
	}
}

func TestContextCancellationAndCredentialExpiryPreserveHistory(t *testing.T) {
	s, d, _, ctx := fixture(t)
	started := startExam(t, s, ctx, "")
	before := d.data.clone()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	d.wantContext = canceled
	if _, err := s.GetExam(canceled, started.Credential, started.Exam.Summary.ID); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("canceled use case: %v", err)
	}
	if _, err := s.Question(canceled, "q-01"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled direct read: %v", err)
	}
	d.wantContext = ctx
	d.now = storedSession(d, started.Credential).ExpiresAt
	view, err := s.GetSession(ctx, started.Credential)
	if err != nil || view.Kind != app.SignedOut || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("expired guest retained access or lost history: %+v %v", view, err)
	}
	if _, err := s.GetExam(ctx, started.Credential, started.Exam.Summary.ID); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("expired guest exam access: %v", err)
	}
	replacement := startExam(t, s, ctx, started.Credential)
	if replacement.Credential == "" || replacement.Credential == started.Credential || len(d.data.exams) != 2 || len(d.data.sessions) != 2 {
		t.Fatal("expired guest must get a new owner while history is retained")
	}
}

func TestCancellationAfterExamLockRollsBackWithoutFeedback(t *testing.T) {
	s, d, _, ctx := fixture(t)
	started := startExam(t, s, ctx, "")
	before := d.data.clone()
	cancelable, cancel := context.WithCancel(ctx)
	defer cancel()
	d.wantContext = cancelable
	d.afterLockExam = cancel
	result, err := s.SubmitExamAnswer(cancelable, started.Credential, answerFor(started.Exam, 0, 2))
	if !errors.Is(err, context.Canceled) || result.Feedback.AnswerPosition != 0 || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("canceled lock wait returned accepted feedback: %v", err)
	}
}

func TestNoGuestSignInAndSessionResolutionFailure(t *testing.T) {
	s, d, m, ctx := fixture(t)
	cmd := issue(t, s, m, ctx, "")
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.Session.Kind != app.Account || result.Credential == "" || d.imports != 0 || len(d.data.sessions) != 1 || len(d.data.accounts) != 1 {
		t.Fatalf("sign-in without guest: %v", err)
	}
	before := d.data.clone()
	d.fail = "lock_session"
	if _, err := s.GetSession(ctx, result.Credential); !errors.Is(err, errStorage) || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("resolution failure: %v", err)
	}
	d.fail = "revoke_session"
	if err := s.Logout(ctx, result.Credential); !errors.Is(err, errStorage) || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("logout failure: %v", err)
	}
	d.fail = ""
	if _, err := s.CompleteEmailSignIn(ctx, cmd); err != nil {
		t.Fatalf("consumed proof should be a committed rejection: %v", err)
	}
	for _, session := range d.data.sessions {
		if session.AccountID == "" {
			t.Fatal("sign-in manufactured an unnecessary guest")
		}
	}
	// Session expiry does not renew an account credential or turn it into a guest.
	d.now = epoch.Add(auth.AccountSessionLifetime)
	view, err := s.GetSession(ctx, result.Credential)
	if err != nil || view.Kind != app.SignedOut || len(d.data.sessions) != 1 {
		t.Fatalf("account expiry: %+v %v", view, err)
	}
}
