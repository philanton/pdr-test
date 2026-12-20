package postgres_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/postgres"
	"github.com/philanton/pdr-test/internal/trainer"
	"github.com/pressly/goose/v3/lock"
)

func TestMigrationsAreForwardIdempotentAndSessionLocked(t *testing.T) {
	d := disposable(t, false)
	conn, err := d.pool.Acquire(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(d.ctx, `SELECT pg_advisory_lock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(d.ctx, 150*time.Millisecond)
	err = postgres.Migrate(ctx, d.url)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("migration ignored held session advisory lock: %v", err)
	}
	var absent bool
	if err := conn.QueryRow(d.ctx, `SELECT to_regclass('accounts') IS NULL`).Scan(&absent); err != nil || !absent {
		t.Fatalf("migration ran while advisory lock held: %v", err)
	}
	if _, err := conn.Exec(d.ctx, `SELECT pg_advisory_unlock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := postgres.Migrate(d.ctx, d.url); err != nil {
			t.Fatal(err)
		}
	}
	if d.count(t, `SELECT count(*) FROM goose_db_version WHERE version_id=1 AND is_applied`) != 1 {
		t.Fatal("migration applied more than once")
	}
}

func TestPoolReadAndTransactionRollbackAndCommitConstraints(t *testing.T) {
	d := seeded(t)
	view, err := d.service.Question(d.ctx, d.questions[0])
	if err != nil || view.ID != d.questions[0] || len(view.Content.Images) != 2 || view.Content.Images[0].Alt != nil || view.Content.Images[1].Alt == nil {
		t.Fatalf("question content: %+v %v", view, err)
	}
	if _, err := d.service.Question(d.ctx, id()); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("missing question: %v", err)
	}
	accountID := id()
	sentinel := errors.New("abort")
	err = d.store.WithinTx(d.ctx, func(tx app.TxStore) error {
		now, err := tx.Now(d.ctx)
		if err != nil {
			return err
		}
		if err := tx.InsertAccount(d.ctx, auth.Account{ID: accountID, CreatedAt: now}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) || d.count(t, `SELECT count(*) FROM accounts`) != 0 {
		t.Fatalf("rollback failed: %v", err)
	}
	// The callback succeeds, but its incomplete ticket violates a DEFERRED
	// constraint at commit. No account or partial exam may escape.
	err = d.store.WithinTx(d.ctx, func(tx app.TxStore) error {
		now, err := tx.Now(d.ctx)
		if err != nil {
			return err
		}
		if err := tx.InsertAccount(d.ctx, auth.Account{ID: accountID, CreatedAt: now}); err != nil {
			return err
		}
		return tx.InsertExam(d.ctx, trainer.ExamSnapshot{ID: id(), Owner: trainer.Owner{AccountID: accountID}, BankVersionID: d.bank, StartedAt: now})
	})
	if !errors.Is(err, trainer.ErrInvalidState) || d.count(t, `SELECT count(*) FROM accounts`) != 0 || d.count(t, `SELECT count(*) FROM exams`) != 0 {
		t.Fatalf("deferred commit failure escaped: %v", err)
	}
	ctx, cancel := context.WithCancel(d.ctx)
	cancel()
	if _, err := d.service.Question(ctx, d.questions[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled pool query: %v", err)
	}
	if err := d.store.WithinTx(ctx, func(app.TxStore) error { t.Fatal("canceled transaction called callback"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled transaction: %v", err)
	}
}

func TestAppRollsBackLateSQLFailuresAndWithholdsAcceptedResults(t *testing.T) {
	d := seeded(t)
	if _, err := d.pool.Exec(d.ctx, `ALTER TABLE question_answer_attempts ADD CONSTRAINT reject_new_slot CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	created, err := d.service.StartExam(d.ctx, "")
	if !errors.Is(err, trainer.ErrInvalidState) || created.Credential != "" || created.Exam.Summary.ID != "" || d.count(t, `SELECT count(*) FROM sessions`) != 0 || d.count(t, `SELECT count(*) FROM exams`) != 0 {
		t.Fatalf("partial guest/ticket escaped SQL failure: %v", err)
	}
	if _, err := d.pool.Exec(d.ctx, `ALTER TABLE question_answer_attempts DROP CONSTRAINT reject_new_slot`); err != nil {
		t.Fatal(err)
	}
	guest := d.start(t, "")
	for i := range 2 {
		if _, err := d.service.SubmitExamAnswer(d.ctx, guest.Credential, app.ExamAnswer{ExamID: guest.Exam.Summary.ID, AttemptID: guest.Exam.Slots[i].AttemptID, AnswerPosition: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.pool.Exec(d.ctx, `ALTER TABLE exams ADD CONSTRAINT reject_terminal CHECK (ended_at IS NULL) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	third := app.ExamAnswer{ExamID: guest.Exam.Summary.ID, AttemptID: guest.Exam.Slots[2].AttemptID, AnswerPosition: 1}
	answer, err := d.service.SubmitExamAnswer(d.ctx, guest.Credential, third)
	if !errors.Is(err, trainer.ErrInvalidState) || answer.Feedback.AnswerPosition != 0 || d.count(t, `SELECT count(*) FROM question_answer_attempts WHERE submitted_at IS NOT NULL`) != 2 {
		t.Fatalf("failed terminal save committed its answer: %v", err)
	}
	if _, err := d.pool.Exec(d.ctx, `ALTER TABLE exams DROP CONSTRAINT reject_terminal`); err != nil {
		t.Fatal(err)
	}
	answer, err = d.service.SubmitExamAnswer(d.ctx, guest.Credential, third)
	if err != nil || answer.Exam.State != trainer.ExamFailed || answer.Exam.EndReason != trainer.EndThirdMistake {
		t.Fatalf("retry after rollback: %+v %v", answer.Exam, err)
	}
	if _, err := d.pool.Exec(d.ctx, `ALTER TABLE email_code_issuances ADD CONSTRAINT reject_budget_write CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	issued, err := d.service.IssueEmailCode(d.ctx, auth.IssueEmailCodeCommand{Email: "not-delivered@example.test", BrowserBinding: "browser", Intent: auth.SignIn})
	if !errors.Is(err, trainer.ErrInvalidState) || issued.ChallengeID != "" || d.count(t, `SELECT count(*) FROM email_code_challenges`) != 0 {
		t.Fatalf("failed issuance saved a challenge: %v", err)
	}
	if _, err := d.mailbox.Latest(d.ctx, "not-delivered@example.test"); err == nil {
		t.Fatal("mail delivered for rolled-back issuance")
	}
}

func TestExamLifecycleAndPracticeProgressThroughApp(t *testing.T) {
	d := seeded(t)
	accountID := id()
	d.session(t, "account-cookie", accountID)
	started := d.start(t, "account-cookie")
	if !started.Created || len(started.Exam.Slots) != 20 || started.Credential != "" {
		t.Fatal("start did not commit an account ticket")
	}
	resumed := d.start(t, "account-cookie")
	if resumed.Created || !reflect.DeepEqual(started.Exam.Slots, resumed.Exam.Slots) || resumed.Exam.Summary.DeadlineAt != started.Exam.Summary.DeadlineAt {
		t.Fatal("resume changed ticket or timing")
	}
	examID := started.Exam.Summary.ID
	if _, err := d.service.ReviewExam(d.ctx, "account-cookie", examID); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("active review: %v", err)
	}
	for i := range 3 {
		answer := app.ExamAnswer{ExamID: examID, AttemptID: started.Exam.Slots[i].AttemptID, AnswerPosition: 1, Unsure: i == 0}
		result, err := d.service.SubmitExamAnswer(d.ctx, "account-cookie", answer)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 && (result.Exam.State != trainer.ExamFailed || result.Exam.EndReason != trainer.EndThirdMistake) {
			t.Fatalf("terminal answer: %+v", result.Exam)
		}
	}
	review, err := d.service.ReviewExam(d.ctx, "account-cookie", examID)
	if err != nil || len(review.Items) != 3 {
		t.Fatalf("review: %+v %v", review, err)
	}
	for i, item := range review.Items {
		if item.Position != i+1 {
			t.Fatal("review lost order or deduplication")
		}
	}
	questionID := started.Exam.Slots[0].Question.ID
	practice := trainer.PracticeSubmission{ID: id(), QuestionID: questionID, AnswerPosition: 2, Unsure: true}
	result, err := d.service.SubmitPracticeAnswer(d.ctx, "account-cookie", practice)
	if err != nil || result.Replay || result.LatestResult != trainer.ResultCorrectUnsure || result.OverallProgress.CorrectUnsure != 1 || result.OverallProgress.Wrong != 2 {
		t.Fatalf("practice: %+v %v", result, err)
	}
	replay, err := d.service.SubmitPracticeAnswer(d.ctx, "account-cookie", practice)
	if err != nil || !replay.Replay || replay.Feedback != result.Feedback || d.count(t, `SELECT count(*) FROM learn_items`) != 1 {
		t.Fatalf("practice replay: %+v %v", replay, err)
	}
	changed := practice
	changed.Unsure = false
	if _, err := d.service.SubmitPracticeAnswer(d.ctx, "account-cookie", changed); !errors.Is(err, trainer.ErrConflict) {
		t.Fatalf("changed practice replay: %v", err)
	}
	manifest, err := d.service.TopicQuestions(d.ctx, "account-cookie", d.topic)
	if err != nil || len(manifest.Questions) != 25 || manifest.Progress.Unanswered != 22 {
		t.Fatalf("batched progress: %+v %v", manifest, err)
	}
	detail, err := d.service.TopicQuestion(d.ctx, "account-cookie", d.topic, questionID)
	if err != nil || detail.LatestResult != trainer.ResultCorrectUnsure {
		t.Fatalf("detail: %+v %v", detail, err)
	}
	empty, err := d.service.TopicQuestions(d.ctx, "account-cookie", d.emptyTopic)
	if err != nil || len(empty.Questions) != 0 || empty.Progress.Total != 0 {
		t.Fatalf("empty topic: %+v %v", empty, err)
	}
	topics, err := d.service.Topics(d.ctx, "account-cookie")
	if err != nil || len(topics.Topics) != 2 || topics.Progress.Total != 25 {
		t.Fatalf("topics: %+v %v", topics, err)
	}
	d.session(t, "another-cookie", id())
	if _, err := d.service.GetExam(d.ctx, "another-cookie", examID); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("exam ownership: %v", err)
	}
	if _, err := d.service.SubmitPracticeAnswer(d.ctx, "another-cookie", practice); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("practice ownership: %v", err)
	}
	reserved := practice
	reserved.ID = started.Exam.Slots[3].AttemptID
	if _, err := d.service.SubmitPracticeAnswer(d.ctx, "account-cookie", reserved); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("exam reservation: %v", err)
	}
}

func TestGuestSignInImportRejectionCountersAndExistingAccount(t *testing.T) {
	d := seeded(t)
	guest := d.start(t, "")
	examID := guest.Exam.Summary.ID
	if _, err := d.service.IssueEmailCode(d.ctx, auth.IssueEmailCodeCommand{Email: "learner@example.test", BrowserBinding: "browser", Intent: auth.SignIn, SessionCredential: guest.Credential}); !errors.Is(err, app.ErrActiveGuestExam) {
		t.Fatalf("live guest gate: %v", err)
	}
	if _, err := d.service.SubmitExamAnswer(d.ctx, guest.Credential, app.ExamAnswer{ExamID: examID, AttemptID: guest.Exam.Slots[0].AttemptID, AnswerPosition: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.service.AbandonExam(d.ctx, guest.Credential, examID); err != nil {
		t.Fatal(err)
	}
	verify := d.issue(t, guest.Credential, "browser", "learner@example.test")
	wrong := verify
	wrong.Code = "invalid"
	rejected, err := d.service.CompleteEmailSignIn(d.ctx, wrong)
	if err != nil || rejected.Rejection != auth.RejectedVerification || d.count(t, `SELECT failed_attempts FROM email_code_challenges WHERE id=$1`, verify.ChallengeID) != 1 {
		t.Fatalf("rejected guess counter did not commit: %v", err)
	}
	// A new exam after issuance must roll back consumption and rotation.
	next := d.start(t, guest.Credential)
	if result, err := d.service.CompleteEmailSignIn(d.ctx, verify); !errors.Is(err, trainer.ErrConflict) || result.Credential != "" || d.count(t, `SELECT count(*) FROM accounts`) != 0 || d.count(t, `SELECT count(*) FROM sessions WHERE revoked_at IS NOT NULL`) != 0 || d.count(t, `SELECT count(*) FROM email_code_challenges WHERE used_at IS NOT NULL`) != 0 {
		t.Fatalf("guest completion conflict did not roll back: %v", err)
	}
	if _, err := d.service.AbandonExam(d.ctx, guest.Credential, next.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	result, err := d.service.CompleteEmailSignIn(d.ctx, verify)
	if err != nil || result.Rejection != "" || result.Credential == "" || result.Session.Kind != app.Account {
		t.Fatalf("verified sign-in: rejection=%s err=%v", result.Rejection, err)
	}
	if d.count(t, `SELECT count(*) FROM exams WHERE account_id IS NOT NULL`) != 2 || d.count(t, `SELECT count(*) FROM sessions WHERE revoked_at IS NOT NULL`) != 1 {
		t.Fatal("rotation and ended guest import did not commit together")
	}
	progress, err := d.service.Topics(d.ctx, result.Credential)
	if err != nil || progress.Progress.Correct != 1 {
		t.Fatalf("imported progress: %+v %v", progress.Progress, err)
	}
	if _, err := d.service.GetExam(d.ctx, guest.Credential, examID); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("retired guest access: %v", err)
	}
	other := d.start(t, "")
	if _, err := d.service.AbandonExam(d.ctx, other.Credential, other.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	existingVerify := d.issue(t, other.Credential, "other-browser", "learner@example.test")
	existing, err := d.service.CompleteEmailSignIn(d.ctx, existingVerify)
	if err != nil || existing.Rejection != "" || d.count(t, `SELECT count(*) FROM accounts`) != 1 || d.count(t, `SELECT count(*) FROM exams WHERE guest_session_id IS NOT NULL`) != 1 {
		t.Fatalf("existing sign-in imported guest history: %v", err)
	}
	identities, err := d.service.Identities(d.ctx, existing.Credential)
	if err != nil || len(identities) != 1 || identities[0].Provider != "email" {
		t.Fatalf("safe identities: %+v %v", identities, err)
	}
	if err := d.service.Logout(d.ctx, existing.Credential); err != nil {
		t.Fatal(err)
	}
	if err := d.service.Logout(d.ctx, existing.Credential); err != nil {
		t.Fatal(err)
	}
	stillLive, err := d.service.GetSession(d.ctx, result.Credential)
	if err != nil || stillLive.Kind != app.Account {
		t.Fatalf("logout revoked another session: %+v %v", stillLive, err)
	}
}

func TestEmailLinkUsesAccountAndSeparateIntent(t *testing.T) {
	d := seeded(t)
	d.session(t, "account-cookie", id())
	issued, err := d.service.IssueEmailCode(d.ctx, auth.IssueEmailCodeCommand{Email: "linked@example.test", BrowserBinding: "browser", Intent: auth.LinkEmail, SessionCredential: "account-cookie"})
	if err != nil || issued.Rejection != "" {
		t.Fatalf("link issuance: %v", err)
	}
	delivery, err := d.mailbox.Latest(d.ctx, "linked@example.test")
	if err != nil {
		t.Fatal(err)
	}
	cmd := auth.CompleteEmailCommand{ChallengeID: issued.ChallengeID, Code: delivery.Code(), BrowserBinding: "browser", SessionCredential: "account-cookie"}
	if rejected, err := d.service.CompleteEmailSignIn(d.ctx, cmd); err != nil || rejected.Rejection != auth.RejectedVerification {
		t.Fatalf("link proof signed in: %v", err)
	}
	result, err := d.service.CompleteEmailLink(d.ctx, cmd)
	if err != nil || result.Rejection != "" || len(result.Identities) != 1 || d.count(t, `SELECT count(*) FROM sessions`) != 1 {
		t.Fatalf("link: %+v %v", result, err)
	}
}

func TestSQLConstraintsRejectInvalidOwnershipAnswersAndTickets(t *testing.T) {
	d := seeded(t)
	accountID := id()
	sessionID := d.session(t, "cookie", accountID)
	started := d.start(t, "cookie")
	for name, sql := range map[string]string{
		"partial answer":    `UPDATE question_answer_attempts SET answer_position=1 WHERE id=$1`,
		"invalid option":    `UPDATE question_answer_attempts SET answer_position=5,unsure=false,submitted_at=clock_timestamp() WHERE id=$1`,
		"incomplete ticket": `DELETE FROM question_answer_attempts WHERE id=$1`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := d.pool.Begin(d.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(d.ctx)
			_, err = tx.Exec(d.ctx, sql, started.Exam.Slots[0].AttemptID)
			if err == nil {
				err = tx.Commit(d.ctx)
			}
			if err == nil {
				t.Fatal("invalid state committed")
			}
		})
	}
	if _, err := d.pool.Exec(d.ctx, `UPDATE exams SET account_id=NULL,guest_session_id=$2 WHERE id=$1`, started.Exam.Summary.ID, sessionID); err == nil {
		t.Fatal("account session accepted as guest owner")
	}
	if _, err := d.pool.Exec(d.ctx, `UPDATE sessions SET account_id=NULL WHERE id=$1`, sessionID); err == nil {
		t.Fatal("session ownership changed")
	}
	if _, err := d.pool.Exec(d.ctx, `UPDATE exams SET guest_session_id=$2 WHERE id=$1`, started.Exam.Summary.ID, sessionID); err == nil {
		t.Fatal("two owners accepted")
	}
	// UUID spelling variants must share an absent-key reservation.
	practiceID := id()
	if err := d.store.WithinTx(d.ctx, func(tx app.TxStore) error {
		_, err := tx.LockPractice(d.ctx, accountID, strings.ToUpper(practiceID))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("cookie"))
	if err := d.store.WithinTx(d.ctx, func(tx app.TxStore) error {
		session, err := tx.LockSession(d.ctx, auth.Digest(digest))
		if err == nil && session.ID != sessionID {
			t.Fatal("session digest lookup mismatch")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
