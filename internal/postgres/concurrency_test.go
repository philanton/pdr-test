package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

// Poll actual PostgreSQL blocking state from the HOLDER connection. This proves
// that the other connection reached the lock, rather than guessing with a sleep.
func waitForBlocked(t *testing.T, ctx context.Context, holder pgx.Tx, blocker int32, queryFragment string) time.Time {
	t.Helper()
	for {
		// PostgreSQL can cache activity statistics for a transaction. The
		// holder stays open while we poll, so explicitly refresh that snapshot.
		if _, err := holder.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
			t.Fatal(err)
		}
		var started time.Time
		err := holder.QueryRow(ctx, `SELECT xact_start FROM pg_stat_activity
            WHERE $1=ANY(pg_blocking_pids(pid)) AND position($2 IN query)>0 LIMIT 1`, blocker, queryFragment).Scan(&started)
		if err == nil {
			return started
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal(err)
		}
		// A polling interval limits observer load; correctness depends on the
		// observed lock, not on how many milliseconds the waiter has run.
		if _, err := holder.Exec(ctx, `SELECT pg_sleep(0.005)`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFreshAnswerWaitsPastDeadlineReplayAndExpiryConflictCommit(t *testing.T) {
	d := seeded(t)
	guest := d.start(t, "")
	examID := guest.Exam.Summary.ID
	accepted := app.ExamAnswer{ExamID: examID, AttemptID: guest.Exam.Slots[0].AttemptID, AnswerPosition: 2, Unsure: true}
	feedback, err := d.service.SubmitExamAnswer(d.ctx, guest.Credential, accepted)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := d.pool.Begin(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(d.ctx)
	var deadline time.Time
	duration := pgtype.Interval{Microseconds: trainer.ExamDuration.Microseconds(), Valid: true}
	// Age the synthetic exam so this regression crosses a real database
	// deadline in three seconds while its accepted answer remains in range.
	if err := holder.QueryRow(d.ctx, `UPDATE exams SET started_at=clock_timestamp()-$2::interval+interval '3 seconds'
        WHERE id=$1 RETURNING started_at+$2::interval`, examID, duration).Scan(&deadline); err != nil {
		t.Fatal(err)
	}
	var blocker int32
	if err := holder.QueryRow(d.ctx, `SELECT pg_backend_pid()`).Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(d.ctx)
	done := make(chan error, 1)
	fresh := app.ExamAnswer{ExamID: examID, AttemptID: guest.Exam.Slots[1].AttemptID, AnswerPosition: 2}
	go func() { _, err := d.service.SubmitExamAnswer(ctx, guest.Credential, fresh); done <- err }()
	joined := false
	defer func() {
		cancel()
		_ = holder.Rollback(d.ctx)
		if !joined {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("answer goroutine did not exit")
			}
		}
	}()
	transactionStart := waitForBlocked(t, d.ctx, holder, blocker, "FROM exams")
	if !transactionStart.Before(deadline) {
		t.Fatal("regression did not begin before deadline")
	}
	// Wait according to DATABASE time, without assuming host clock agreement.
	if _, err := holder.Exec(d.ctx, `SELECT pg_sleep(GREATEST(0,EXTRACT(EPOCH FROM ($1::timestamptz-clock_timestamp())))+0.01)`, deadline); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(d.ctx); err != nil {
		t.Fatal(err)
	}
	err = <-done
	joined = true
	var conflict *trainer.ExamConflict
	if !errors.As(err, &conflict) || !errors.Is(err, trainer.ErrConflict) || conflict.Exam.State != trainer.ExamFailed || conflict.Exam.EndReason != trainer.EndExpired || conflict.Exam.Score == nil || *conflict.Exam.Score != 1 || !conflict.Exam.EndedAt.Equal(deadline) {
		t.Fatalf("answer after real lock wait: conflict=%+v err=%v", conflict, err)
	}
	if d.count(t, `SELECT count(*) FROM question_answer_attempts WHERE id=$1 AND submitted_at IS NOT NULL`, fresh.AttemptID) != 0 {
		t.Fatal("fresh slot changed after deadline")
	}
	if d.count(t, `SELECT count(*) FROM exams WHERE id=$1 AND ended_at IS NOT NULL`, examID) != 0 {
		t.Fatal("fresh answer conflict unexpectedly materialized expiry")
	}
	replay, err := d.service.SubmitExamAnswer(d.ctx, guest.Credential, accepted)
	if err != nil || replay.Feedback != feedback.Feedback || replay.Exam.EndReason != trainer.EndExpired || replay.Exam.State != trainer.ExamFailed {
		t.Fatalf("accepted replay after expiry: %+v %v", replay, err)
	}
	if d.count(t, `SELECT count(*) FROM exams WHERE id=$1 AND ended_at IS NOT NULL`, examID) != 0 {
		t.Fatal("exact replay wrote lazy expiry")
	}
	_, err = d.service.AbandonExam(d.ctx, guest.Credential, examID)
	if !errors.As(err, &conflict) || conflict.Exam.EndReason != trainer.EndExpired {
		t.Fatalf("expired abandonment: %v", err)
	}
	var ended time.Time
	var score int
	var abandoned bool
	if err := d.pool.QueryRow(d.ctx, `SELECT ended_at,score,abandoned FROM exams WHERE id=$1`, examID).Scan(&ended, &score, &abandoned); err != nil {
		t.Fatal(err)
	}
	if !ended.Equal(deadline) || score != 1 || abandoned {
		t.Fatal("expected abandonment conflict rolled back or relabeled expiry")
	}
}

func TestTwoSessionsSerializeAccountStartAndPracticeRetry(t *testing.T) {
	d := seeded(t)
	account := id()
	d.session(t, "cookie-a", account)
	d.session(t, "cookie-b", account)
	start := make(chan struct{})
	results := make(chan app.StartExamResult, 2)
	failures := make(chan error, 2)
	var workers sync.WaitGroup
	for _, cookie := range []string{"cookie-a", "cookie-b"} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			result, err := d.service.StartExam(d.ctx, cookie)
			results <- result
			failures <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	created := 0
	examID := ""
	for result := range results {
		if result.Created {
			created++
		}
		if examID != "" && examID != result.Exam.Summary.ID {
			t.Fatal("two active account exams")
		}
		examID = result.Exam.Summary.ID
	}
	if created != 1 || d.count(t, `SELECT count(*) FROM exams`) != 1 || d.count(t, `SELECT count(*) FROM question_answer_attempts`) != 20 {
		t.Fatal("account start did not serialize atomic ticket creation")
	}
	submission := trainer.PracticeSubmission{ID: id(), QuestionID: d.questions[0], AnswerPosition: 2}
	practiceResults := make(chan trainer.PracticeAnswerResult, 2)
	failures = make(chan error, 2)
	start = make(chan struct{})
	for _, cookie := range []string{"cookie-a", "cookie-b"} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			result, err := d.service.SubmitPracticeAnswer(d.ctx, cookie, submission)
			practiceResults <- result
			failures <- err
		}()
	}
	close(start)
	workers.Wait()
	close(practiceResults)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	replays := 0
	for result := range practiceResults {
		if result.Replay {
			replays++
		}
	}
	if replays != 1 || d.count(t, `SELECT count(*) FROM learn_items`) != 1 {
		t.Fatal("absent practice ID was not serialized")
	}
}

func TestGuestOwnerSharesAuthSessionRowLockAndCancellation(t *testing.T) {
	d := seeded(t)
	sessionID := d.session(t, "guest-cookie", "")
	holder, err := d.pool.Begin(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(d.ctx)
	if _, err := holder.Exec(d.ctx, `SELECT id FROM sessions WHERE id=$1 FOR UPDATE`, sessionID); err != nil {
		t.Fatal(err)
	}
	var blocker int32
	if err := holder.QueryRow(d.ctx, `SELECT pg_backend_pid()`).Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(d.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- d.store.WithinTx(ctx, func(tx app.TxStore) error { return tx.LockOwner(ctx, trainer.Owner{GuestSessionID: sessionID}) })
	}()
	joined := false
	defer func() {
		cancel()
		_ = holder.Rollback(d.ctx)
		if !joined {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Error("owner waiter did not exit")
			}
		}
	}()
	waitForBlocked(t, d.ctx, holder, blocker, "FROM sessions")
	cancel()
	err = <-done
	joined = true
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("lock wait ignored cancellation: %v", err)
	}
	if err := holder.Commit(d.ctx); err != nil {
		t.Fatal(err)
	}
	// The cancelled transaction released its connection and locks.
	if err := d.store.WithinTx(d.ctx, func(tx app.TxStore) error { return tx.LockOwner(d.ctx, trainer.Owner{GuestSessionID: sessionID}) }); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentEmailBudgetAndFlowReplacementRetainIssuances(t *testing.T) {
	d := seeded(t)
	var workers sync.WaitGroup
	results := make(chan auth.IssueEmailCodeResult, 6)
	failures := make(chan error, 6)
	start := make(chan struct{})
	for i := range 6 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			result, err := d.service.IssueEmailCode(d.ctx, auth.IssueEmailCodeCommand{Email: " shared@example.test ", BrowserBinding: fmt.Sprintf("browser-%d", i), Intent: auth.SignIn})
			results <- result
			failures <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	accepted, rejected := 0, 0
	for result := range results {
		if result.Rejection == "" {
			accepted++
		} else if result.Rejection == auth.RejectedBudget {
			rejected++
		} else {
			t.Fatalf("unexpected rejection: %s", result.Rejection)
		}
	}
	if accepted != 5 || rejected != 1 || d.count(t, `SELECT count(*) FROM email_code_issuances`) != 5 {
		t.Fatal("shared absent email budget did not serialize")
	}
	cmd := d.issue(t, "", "replacement-browser", "replace@example.test")
	if _, err := d.pool.Exec(d.ctx, `UPDATE email_code_challenges SET created_at=created_at-interval '61 seconds',expires_at=expires_at-interval '61 seconds' WHERE id=$1`, cmd.ChallengeID); err != nil {
		t.Fatal(err)
	}
	newest := d.issue(t, "", "replacement-browser", "edited@example.test")
	if newest.ChallengeID == cmd.ChallengeID || d.count(t, `SELECT count(*) FROM email_code_issuances WHERE email IN ('replace@example.test','edited@example.test')`) != 2 {
		t.Fatal("replacement reused a challenge or refunded its old issuance")
	}
	if result, err := d.service.CompleteEmailSignIn(d.ctx, cmd); err != nil || result.Rejection != auth.RejectedVerification {
		t.Fatalf("stale flow remained usable: %v", err)
	}
}

func TestExpiryBatchSkipsLockedRowsAndHonorsBound(t *testing.T) {
	d := seeded(t)
	guests := []app.StartExamResult{d.start(t, ""), d.start(t, ""), d.start(t, "")}
	duration := pgtype.Interval{Microseconds: trainer.ExamDuration.Microseconds(), Valid: true}
	if _, err := d.pool.Exec(d.ctx, `UPDATE exams SET started_at=clock_timestamp()-$1::interval-interval '1 minute'`, duration); err != nil {
		t.Fatal(err)
	}
	holder, err := d.pool.Begin(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(d.ctx)
	if _, err := holder.Exec(d.ctx, `SELECT id FROM exams WHERE id=$1 FOR UPDATE`, guests[0].Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(d.ctx, 2*time.Second)
	defer cancel()
	count, err := d.service.ExpireExams(ctx, 1)
	if err != nil || count != 1 || d.count(t, `SELECT count(*) FROM exams WHERE ended_at IS NOT NULL`) != 1 {
		t.Fatalf("bounded SKIP LOCKED sweep: count=%d err=%v", count, err)
	}
	count, err = d.service.ExpireExams(ctx, 5)
	if err != nil || count != 1 {
		t.Fatalf("sweep waited for locked row: count=%d err=%v", count, err)
	}
	if err := holder.Commit(d.ctx); err != nil {
		t.Fatal(err)
	}
	count, err = d.service.ExpireExams(d.ctx, 5)
	if err != nil || count != 1 || d.count(t, `SELECT count(*) FROM exams WHERE ended_at=started_at+$1::interval AND score=0 AND NOT abandoned`, duration) != 3 {
		t.Fatalf("remaining expiry batch: count=%d err=%v", count, err)
	}
}
