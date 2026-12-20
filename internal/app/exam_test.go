package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/trainer"
)

func startExam(t *testing.T, s *app.Service, ctx context.Context, credential string) app.StartExamResult {
	t.Helper()
	result, err := s.StartExam(ctx, credential)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func answerFor(exam trainer.ExamView, slot, position int) app.ExamAnswer {
	return app.ExamAnswer{ExamID: exam.Summary.ID, AttemptID: exam.Slots[slot].AttemptID, AnswerPosition: position}
}

func submit(t *testing.T, s *app.Service, ctx context.Context, credential string, exam trainer.ExamView, slot, position int) trainer.ExamAnswerResult {
	t.Helper()
	result, err := s.SubmitExamAnswer(ctx, credential, answerFor(exam, slot, position))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestIndependentQuestionReadUsesPool(t *testing.T) {
	s, d, _, ctx := fixture(t)
	view, err := s.Question(ctx, "q-01")
	if err != nil || view.ID != "q-01" || view.Content.Prompt == "" || d.begins != 0 || d.directReads != 1 {
		t.Fatalf("independent read: %+v, %v; begins=%d, reads=%d", view, err, d.begins, d.directReads)
	}
	if _, err := s.Question(ctx, "missing"); !errors.Is(err, trainer.ErrNotFound) || d.begins != 0 {
		t.Fatalf("missing question: %v", err)
	}
	d.fail = "pool_question"
	if _, err := s.Question(ctx, "q-01"); !errors.Is(err, errStorage) {
		t.Fatalf("read failure: %v", err)
	}
}

func TestSessionDoesNotCreateGuestAndStartIsAtomic(t *testing.T) {
	s, d, _, ctx := fixture(t)
	view, err := s.GetSession(ctx, "")
	if err != nil || view.Kind != app.SignedOut || len(d.data.sessions) != 0 {
		t.Fatalf("signed-out session: %+v %v", view, err)
	}
	first := startExam(t, s, ctx, "")
	if !first.Created || first.Credential == "" || len(first.Exam.Slots) != 20 || len(d.data.exams) != 1 || len(d.data.sessions) != 1 {
		t.Fatalf("start: created=%v slots=%d exams=%d sessions=%d", first.Created, len(first.Exam.Slots), len(d.data.exams), len(d.data.sessions))
	}
	guest := storedSession(d, first.Credential)
	if guest.ID == "" || guest.AccountID != "" || !guest.ExpiresAt.Equal(epoch.Add(7*24*time.Hour)) {
		t.Fatal("new guest credential does not resolve to a fixed-lifetime guest")
	}
	if d.data.exams[first.Exam.Summary.ID].Owner.GuestSessionID != guest.ID || !slices.Contains(d.calls, "lock_owner:session:"+guest.ID) {
		t.Fatal("start did not use the proven guest and shared owner lock")
	}
	seenQuestions, seenAttempts := map[string]bool{}, map[string]bool{}
	for _, slot := range first.Exam.Slots {
		if seenQuestions[slot.Question.ID] || seenAttempts[slot.AttemptID] || slot.Feedback != nil {
			t.Fatal("ticket contains duplicate IDs or unsubmitted feedback")
		}
		seenQuestions[slot.Question.ID], seenAttempts[slot.AttemptID] = true, true
	}
	d.now = epoch.Add(time.Minute)
	resumed := startExam(t, s, ctx, first.Credential)
	if resumed.Created || resumed.Credential != "" || !reflect.DeepEqual(resumed.Exam.Slots, first.Exam.Slots) || resumed.Exam.Summary.StartedAt != first.Exam.Summary.StartedAt || len(d.data.exams) != 1 {
		t.Fatal("resume replaced the ticket, time or credential")
	}
	view, err = s.GetSession(ctx, first.Credential)
	if err != nil || view.Kind != app.Guest || view.ActiveExamID != first.Exam.Summary.ID {
		t.Fatalf("guest home: %+v %v", view, err)
	}
}

func TestStartFailuresNeverPublishGuestOrPartialTicket(t *testing.T) {
	for _, failure := range []string{"insert_session", "catalog", "insert_exam", "commit"} {
		t.Run(failure, func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			if failure == "commit" {
				d.commitFailure = true
			} else {
				d.fail = failure
			}
			result, err := s.StartExam(ctx, "")
			if !errors.Is(err, errStorage) || result.Credential != "" || result.Exam.Summary.ID != "" || len(d.data.exams) != 0 || len(d.data.sessions) != 0 || d.rollbacks != 1 || d.commits != 0 {
				t.Fatalf("partial start escaped: result=%+v err=%v commits=%d rollbacks=%d", result, err, d.commits, d.rollbacks)
			}
		})
	}
}

func TestAccountSessionsResumeTheSameOwnedExam(t *testing.T) {
	s, d, _, ctx := fixture(t)
	seedSession(d, "first-cookie", "first-session", "account")
	seedSession(d, "second-cookie", "second-session", "account")
	first := startExam(t, s, ctx, "first-cookie")
	second := startExam(t, s, ctx, "second-cookie")
	if first.Credential != "" || second.Credential != "" || second.Created || !reflect.DeepEqual(first.Exam, second.Exam) || len(d.data.exams) != 1 {
		t.Fatal("account sessions did not share the account's active exam")
	}
}

func TestAnswerTerminalWriteReplayAndOwnership(t *testing.T) {
	for _, outcome := range []string{"third mistake", "complete"} {
		t.Run(outcome, func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			seedSession(d, "account-cookie", "session", "account")
			exam := startExam(t, s, ctx, "account-cookie").Exam
			count, position, state, reason := 3, 1, trainer.ExamFailed, trainer.EndThirdMistake
			if outcome == "complete" {
				count, position, state, reason = 20, 2, trainer.ExamPassed, trainer.EndComplete
			}
			for i := range count - 1 {
				submit(t, s, ctx, "account-cookie", exam, i, position)
			}
			before := d.data.clone()
			d.fail = "save_exam"
			failed, err := s.SubmitExamAnswer(ctx, "account-cookie", answerFor(exam, count-1, position))
			if !errors.Is(err, errStorage) || failed.Feedback.AnswerPosition != 0 || !reflect.DeepEqual(before, d.data) {
				t.Fatal("failed terminal write leaked an answer or result")
			}
			d.fail = ""
			result := submit(t, s, ctx, "account-cookie", exam, count-1, position)
			change := d.changes[len(d.changes)-1]
			if result.Exam.State != state || result.Exam.EndReason != reason || change.Answer == nil || change.End == nil || d.data.exams[exam.Summary.ID].End == nil {
				t.Fatalf("non-atomic terminal transition: %+v %+v", result.Exam, change)
			}
			before = d.data.clone()
			d.now = epoch.Add(trainer.ExamDuration + time.Minute)
			replay := submit(t, s, ctx, "account-cookie", exam, 0, position)
			if replay.Feedback != submitFeedback(before.exams[exam.Summary.ID].Slots[0]) || !reflect.DeepEqual(before, d.data) {
				t.Fatal("exact replay rewrote history or lost feedback")
			}
			changed := answerFor(exam, 0, 3-position)
			if _, err := s.SubmitExamAnswer(ctx, "account-cookie", changed); !errors.Is(err, trainer.ErrConflict) || !reflect.DeepEqual(before, d.data) {
				t.Fatalf("changed replay: %v", err)
			}
			seedSession(d, "other-cookie", "other-session", "other-account")
			if _, err := s.GetExam(ctx, "other-cookie", exam.Summary.ID); !errors.Is(err, trainer.ErrNotFound) {
				t.Fatalf("private exam accessible: %v", err)
			}
		})
	}
}

func submitFeedback(slot trainer.ExamSlotSnapshot) trainer.Feedback {
	a := slot.Answer
	return trainer.Feedback{AnswerPosition: a.AnswerPosition, CorrectAnswerPosition: 2, Correct: a.AnswerPosition == 2, Unsure: a.Unsure, SubmittedAt: a.SubmittedAt}
}

func TestAuthoritativeExpiryReplayAndAbandonConflictCommit(t *testing.T) {
	for _, correct := range []int{17, 18} {
		t.Run(fmt.Sprint(correct), func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			started := startExam(t, s, ctx, "")
			for i := range correct {
				submit(t, s, ctx, started.Credential, started.Exam, i, 2)
			}
			// The request began before expiry; authoritative time advances only
			// once trainer obtains the exam lock.
			d.now = epoch.Add(trainer.ExamDuration - time.Nanosecond)
			d.afterLockExam = func() { d.now = epoch.Add(trainer.ExamDuration) }
			before := d.data.clone()
			_, err := s.SubmitExamAnswer(ctx, started.Credential, answerFor(started.Exam, correct, 2))
			var conflict *trainer.ExamConflict
			if !errors.As(err, &conflict) || conflict.Exam.EndReason != trainer.EndExpired || !reflect.DeepEqual(before, d.data) {
				t.Fatalf("fresh deadline answer: %v", err)
			}
			result := submit(t, s, ctx, started.Credential, started.Exam, 0, 2)
			if result.Exam.EndReason != trainer.EndExpired || !reflect.DeepEqual(before, d.data) {
				t.Fatal("deadline replay must not lazily write expiry")
			}
			commits := d.commits
			_, err = s.AbandonExam(ctx, started.Credential, started.Exam.Summary.ID)
			end := d.data.exams[started.Exam.Summary.ID].End
			if !errors.As(err, &conflict) || end == nil || end.Abandoned || end.Score != correct || !end.EndedAt.Equal(epoch.Add(trainer.ExamDuration)) || d.commits != commits+1 {
				t.Fatalf("expiry lost on abandon conflict: end=%+v err=%v", end, err)
			}
			view, err := s.GetExam(ctx, started.Credential, started.Exam.Summary.ID)
			want := trainer.ExamFailed
			if correct == 18 {
				want = trainer.ExamPassed
			}
			if err != nil || view.Summary.State != want {
				t.Fatalf("authoritative result: %+v %v", view.Summary, err)
			}
		})
	}
}

func TestExpiryPersistenceFailureOverridesExpectedConflict(t *testing.T) {
	for _, failure := range []string{"save_exam", "commit"} {
		t.Run(failure, func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			started := startExam(t, s, ctx, "")
			d.now = epoch.Add(trainer.ExamDuration)
			before := d.data.clone()
			if failure == "commit" {
				d.commitFailure = true
			} else {
				d.fail = failure
			}
			_, err := s.AbandonExam(ctx, started.Credential, started.Exam.Summary.ID)
			if !errors.Is(err, errStorage) || errors.Is(err, trainer.ErrConflict) || !reflect.DeepEqual(before, d.data) {
				t.Fatalf("expiry failure: %v", err)
			}
		})
	}
}

func TestAbandonReviewAndRestart(t *testing.T) {
	s, d, _, ctx := fixture(t)
	started := startExam(t, s, ctx, "")
	if _, err := s.ReviewExam(ctx, started.Credential, started.Exam.Summary.ID); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("active review: %v", err)
	}
	for i, answer := range []struct {
		position int
		unsure   bool
	}{{1, true}, {2, true}, {1, false}, {2, false}} {
		cmd := answerFor(started.Exam, i, answer.position)
		cmd.Unsure = answer.unsure
		if _, err := s.SubmitExamAnswer(ctx, started.Credential, cmd); err != nil {
			t.Fatal(err)
		}
	}
	d.now = epoch.Add(time.Minute)
	abandoned, err := s.AbandonExam(ctx, started.Credential, started.Exam.Summary.ID)
	if err != nil || abandoned.Summary.State != trainer.ExamAbandoned || *abandoned.Summary.Score != 2 {
		t.Fatalf("abandon: %+v %v", abandoned.Summary, err)
	}
	before := d.data.clone()
	if _, err := s.AbandonExam(ctx, started.Credential, started.Exam.Summary.ID); err != nil || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("abandon replay: %v", err)
	}
	review, err := s.ReviewExam(ctx, started.Credential, started.Exam.Summary.ID)
	if err != nil || len(review.Items) != 3 {
		t.Fatalf("wrong/unsure review: %+v %v", review, err)
	}
	for i, item := range review.Items {
		if item.Position != i+1 || item.Feedback.AnswerPosition == 0 {
			t.Fatal("review was duplicated, unordered or included unanswered slots")
		}
	}
	submit(t, s, ctx, started.Credential, started.Exam, 3, 2)
	next := startExam(t, s, ctx, started.Credential)
	if !next.Created || next.Exam.Summary.ID == started.Exam.Summary.ID || next.Credential != "" {
		t.Fatal("restart must create a separate exam under the same guest")
	}
}

func TestReadFinalizesExpiryAndStartRollsBackExpiryWithFailedNewTicket(t *testing.T) {
	for _, operation := range []string{"session", "get", "review", "start"} {
		t.Run(operation, func(t *testing.T) {
			s, d, _, ctx := fixture(t)
			started := startExam(t, s, ctx, "")
			d.now = epoch.Add(trainer.ExamDuration)
			var err error
			switch operation {
			case "session":
				var session app.Session
				session, err = s.GetSession(ctx, started.Credential)
				if session.ActiveExamID != "" || session.LastEndedExamID != started.Exam.Summary.ID {
					t.Fatalf("home expiry: %+v", session)
				}
			case "get":
				_, err = s.GetExam(ctx, started.Credential, started.Exam.Summary.ID)
			case "review":
				_, err = s.ReviewExam(ctx, started.Credential, started.Exam.Summary.ID)
			case "start":
				before := d.data.clone()
				d.fail = "insert_exam"
				_, err = s.StartExam(ctx, started.Credential)
				if !errors.Is(err, errStorage) || !reflect.DeepEqual(before, d.data) {
					t.Fatal("failed new ticket committed the previous expiry")
				}
				d.fail = ""
				_, err = s.StartExam(ctx, started.Credential)
			}
			if err != nil || d.data.exams[started.Exam.Summary.ID].End == nil {
				t.Fatalf("expiry not finalized: %v", err)
			}
		})
	}
}

func TestSweepBoundedBatchAndAtomicRollback(t *testing.T) {
	s, d, _, ctx := fixture(t)
	for range 3 {
		startExam(t, s, ctx, "")
	}
	d.now = epoch.Add(trainer.ExamDuration)
	before := d.data.clone()
	d.fail, d.failOnCall = "save_exam", 2
	if count, err := s.ExpireExams(ctx, 2); !errors.Is(err, errStorage) || count != 0 || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("partial sweep: count=%d err=%v", count, err)
	}
	d.fail = ""
	for _, want := range []int{2, 1, 0} {
		if count, err := s.ExpireExams(ctx, 2); err != nil || count != want {
			t.Fatalf("sweep: count=%d want=%d err=%v", count, want, err)
		}
	}
	if _, err := s.ExpireExams(ctx, 0); !errors.Is(err, trainer.ErrInvalid) {
		t.Fatalf("unbounded sweep accepted: %v", err)
	}
}
