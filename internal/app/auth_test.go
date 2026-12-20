package app_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

func issueCommand(credential string) auth.IssueEmailCodeCommand {
	return auth.IssueEmailCodeCommand{Email: "learner@example.test", BrowserBinding: "trusted-browser-secret", Intent: auth.SignIn, SessionCredential: credential}
}

// This sender helper simulates the learner reading a delivered message. App
// itself never extracts the plaintext from Delivery.
func (s *sender) verification(credential string) auth.CompleteEmailCommand {
	delivery := s.deliveries[len(s.deliveries)-1]
	return auth.CompleteEmailCommand{ChallengeID: delivery.ChallengeID, Code: delivery.Code(), BrowserBinding: "trusted-browser-secret", SessionCredential: credential}
}

func issue(t *testing.T, s *app.Service, m *sender, ctx context.Context, credential string) auth.CompleteEmailCommand {
	t.Helper()
	result, err := s.IssueEmailCode(ctx, issueCommand(credential))
	if err != nil || result.Rejection != "" || result.ChallengeID == "" {
		t.Fatalf("issue: rejection=%s err=%v", result.Rejection, err)
	}
	return m.verification(credential)
}

func TestChallengeDeliveryFollowsCommitAndFailureRetainsIssuance(t *testing.T) {
	for _, failure := range []string{"insert_challenge", "commit", "send", "none"} {
		t.Run(failure, func(t *testing.T) {
			s, d, m, ctx := fixture(t)
			switch failure {
			case "commit":
				d.commitFailure = true
			case "send":
				m.fail = true
			case "insert_challenge":
				d.fail = failure
			}
			result, err := s.IssueEmailCode(ctx, issueCommand(""))
			if failure == "none" || failure == "send" {
				if result.ChallengeID == "" || len(m.deliveries) != 1 || len(d.data.challenges) != 1 || len(d.data.issuances["learner@example.test"]) != 1 || d.commits != 1 {
					t.Fatal("committed issuance was lost or delivered out of order")
				}
				if (failure == "send" && !errors.Is(err, errStorage)) || (failure == "none" && err != nil) {
					t.Fatalf("delivery outcome: %v", err)
				}
				m.fail = false
				retry, err := s.IssueEmailCode(ctx, issueCommand(""))
				if err != nil || retry.Rejection != auth.RejectedCooldown || len(m.deliveries) != 1 {
					t.Fatal("committed issuance cooldown was refunded or rejection sent mail")
				}
			} else if !errors.Is(err, errStorage) || result.ChallengeID != "" || len(m.deliveries) != 0 || len(d.data.challenges) != 0 || len(d.data.issuances) != 0 {
				t.Fatalf("failed issuance escaped: %v", err)
			}
		})
	}
}

func TestSignInGateAtIssuanceAndVerifiedCompletion(t *testing.T) {
	s, d, m, ctx := fixture(t)
	seedSession(d, "guest-cookie", "guest-session", "")
	verification := issue(t, s, m, ctx, "guest-cookie")
	started := startExam(t, s, ctx, "guest-cookie")
	before := d.data.clone()
	if _, err := s.IssueEmailCode(ctx, issueCommand("guest-cookie")); !errors.Is(err, app.ErrActiveGuestExam) || len(m.deliveries) != 1 || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("issuance ignored live guest exam: %v", err)
	}
	// A new exam appeared after issuance. Completion must consume/rotate in
	// its transaction and then roll ALL of that back when trainer rechecks.
	result, err := s.CompleteEmailSignIn(ctx, verification)
	var conflict *trainer.ExamConflict
	if !errors.As(err, &conflict) || conflict.Exam.ID != started.Exam.Summary.ID || result.Credential != "" || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("completion did not roll back live-exam conflict: %v", err)
	}
	if !slices.Contains(d.calls, "lock_owner:session:guest-session") {
		t.Fatal("completion did not use the same session ownership lock as start")
	}
	if _, err := s.AbandonExam(ctx, "guest-cookie", started.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	// Rollback kept the code usable and guest credential live.
	result, err = s.CompleteEmailSignIn(ctx, verification)
	if err != nil || result.Rejection != "" || result.Credential == "" || result.Session.Kind != app.Account {
		t.Fatalf("completion after abandonment: rejection=%s err=%v", result.Rejection, err)
	}
}

func TestWrongGuessCommitsButStorageFailureRollsBack(t *testing.T) {
	s, d, m, ctx := fixture(t)
	cmd := issue(t, s, m, ctx, "")
	cmd.Code = "not-a-code"
	before := d.data.clone()
	d.fail = "save_challenge"
	if result, err := s.CompleteEmailSignIn(ctx, cmd); !errors.Is(err, errStorage) || result.Rejection != "" || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("failed counter write was committed: %v", err)
	}
	d.fail = ""
	for want := 1; want <= auth.MaxFailedAttempts; want++ {
		commits := d.commits
		result, err := s.CompleteEmailSignIn(ctx, cmd)
		if err != nil || result.Rejection != auth.RejectedVerification || result.Credential != "" || d.commits != commits+1 {
			t.Fatalf("guess rejection must commit: rejection=%s err=%v", result.Rejection, err)
		}
		for _, challenge := range d.data.challenges {
			if challenge.FailedAttempts != want {
				t.Fatalf("counter=%d want=%d", challenge.FailedAttempts, want)
			}
		}
	}
	correct := m.verification("")
	result, err := s.CompleteEmailSignIn(ctx, correct)
	if err != nil || result.Rejection != auth.RejectedVerification || len(d.data.accounts) != 0 || len(d.data.sessions) != 0 {
		t.Fatal("exhausted challenge still signed in")
	}
}

func TestNewAccountImportsAllEligibleGuestExamsAndOverdueResult(t *testing.T) {
	s, d, m, ctx := fixture(t)
	first := startExam(t, s, ctx, "")
	credential := first.Credential
	guestID := storedSession(d, credential).ID
	submit(t, s, ctx, credential, first.Exam, 0, 2)
	if _, err := s.AbandonExam(ctx, credential, first.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	second := startExam(t, s, ctx, credential)
	submit(t, s, ctx, credential, second.Exam, 0, 1)
	if _, err := s.AbandonExam(ctx, credential, second.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	// This unrelated guest history must remain private to its original owner.
	other := startExam(t, s, ctx, "")
	if _, err := s.AbandonExam(ctx, other.Credential, other.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	cmd := issue(t, s, m, ctx, credential)
	overdue := startExam(t, s, ctx, credential)
	submit(t, s, ctx, credential, overdue.Exam, 1, 2)
	d.now = epoch.Add(trainer.ExamDuration)
	// Keep the challenge live while the exam becomes due. Issuance precedes
	// exam start by design; advance its timestamps as synthetic setup only.
	for flow, challenge := range d.data.challenges {
		challenge.CreatedAt = epoch.Add(15 * time.Minute)
		challenge.ExpiresAt = challenge.CreatedAt.Add(auth.CodeLifetime)
		d.data.challenges[flow] = challenge
	}
	before := d.data.clone()
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.Rejection != "" || result.Credential == "" || result.Session.Kind != app.Account || result.Session.ActiveExamID != "" || result.Session.LastEndedExamID != overdue.Exam.Summary.ID {
		t.Fatalf("new account sign-in: session=%+v rejection=%s err=%v", result.Session, result.Rejection, err)
	}
	account := storedSession(d, result.Credential)
	if account.AccountID == "" || account.ID == guestID || !account.ExpiresAt.Equal(d.now.Add(auth.AccountSessionLifetime)) || storedSession(d, credential).RevokedAt.IsZero() || d.imports != 1 {
		t.Fatal("account/rotation/import not committed together")
	}
	for id, original := range before.exams {
		exam := d.data.exams[id]
		if original.Owner.GuestSessionID != guestID {
			if !reflect.DeepEqual(exam, original) {
				t.Fatal("another guest's history was imported")
			}
			continue
		}
		if exam.Owner.AccountID != account.AccountID || exam.Owner.GuestSessionID != "" || !reflect.DeepEqual(exam.Slots, original.Slots) || exam.ID != original.ID || exam.StartedAt != original.StartedAt || exam.BankVersionID != original.BankVersionID {
			t.Fatal("guest import did not preserve the exam")
		}
		if id == overdue.Exam.Summary.ID {
			if exam.End == nil || exam.End.Abandoned || exam.End.Score != 1 || !exam.End.EndedAt.Equal(epoch.Add(trainer.ExamDuration)) {
				t.Fatal("overdue guest exam was not finalized before import")
			}
		} else if !reflect.DeepEqual(exam.End, original.End) {
			t.Fatal("import changed an ended result")
		}
	}
	progress, err := s.Topics(ctx, result.Credential)
	if err != nil || progress.Progress.Total != 25 || progress.Progress.Correct+progress.Progress.Wrong == 0 {
		t.Fatalf("import not visible in account progress: %+v %v", progress.Progress, err)
	}
	if _, err := s.GetExam(ctx, credential, first.Exam.Summary.ID); !errors.Is(err, trainer.ErrNotFound) {
		t.Fatalf("retired guest still accesses history: %v", err)
	}
}

func TestExistingAccountDoesNotImportGuestHistory(t *testing.T) {
	s, d, m, ctx := fixture(t)
	seedSession(d, "account-cookie", "account-session", "existing-account")
	d.data.identities["learner@example.test"] = auth.EmailIdentity{ID: "identity", AccountID: "existing-account", Email: "learner@example.test", CreatedAt: epoch}
	guest := startExam(t, s, ctx, "")
	if _, err := s.AbandonExam(ctx, guest.Credential, guest.Exam.Summary.ID); err != nil {
		t.Fatal(err)
	}
	original := cloneExam(d.data.exams[guest.Exam.Summary.ID])
	cmd := issue(t, s, m, ctx, guest.Credential)
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.Rejection != "" || result.Session.Kind != app.Account || d.imports != 0 || len(d.data.accounts) != 1 || !reflect.DeepEqual(original, d.data.exams[guest.Exam.Summary.ID]) {
		t.Fatalf("existing account imported history: %v", err)
	}
	if storedSession(d, result.Credential).AccountID != "existing-account" || storedSession(d, guest.Credential).RevokedAt.IsZero() {
		t.Fatal("existing account sign-in did not rotate the proven guest")
	}
}

func TestExistingAccountStillRechecksLiveGuestExam(t *testing.T) {
	s, d, m, ctx := fixture(t)
	seedSession(d, "guest-cookie", "guest-session", "")
	d.data.accounts["existing-account"] = auth.Account{ID: "existing-account", CreatedAt: epoch}
	d.data.identities["learner@example.test"] = auth.EmailIdentity{ID: "identity", AccountID: "existing-account", Email: "learner@example.test", CreatedAt: epoch}
	cmd := issue(t, s, m, ctx, "guest-cookie")
	startExam(t, s, ctx, "guest-cookie")
	before := d.data.clone()
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if !errors.Is(err, trainer.ErrConflict) || result.Credential != "" || d.imports != 0 || !reflect.DeepEqual(before, d.data) {
		t.Fatalf("existing account bypassed the guest exam gate: %v", err)
	}
}

func TestIssuanceFinalizesOverdueExamBeforeSending(t *testing.T) {
	s, d, m, ctx := fixture(t)
	guest := startExam(t, s, ctx, "")
	d.now = epoch.Add(trainer.ExamDuration)
	result, err := s.IssueEmailCode(ctx, issueCommand(guest.Credential))
	if err != nil || result.Rejection != "" || len(m.deliveries) != 1 || d.data.exams[guest.Exam.Summary.ID].End == nil {
		t.Fatalf("overdue exam incorrectly blocked issuance: %v", err)
	}
}

func TestSignInRollsBackEveryParticipatingWriteAndCommitFailure(t *testing.T) {
	for _, failure := range []string{"save_challenge", "insert_account", "insert_identity", "insert_session", "revoke_session", "transfer_guest", "post_import_status", "commit"} {
		t.Run(failure, func(t *testing.T) {
			s, d, m, ctx := fixture(t)
			guest := startExam(t, s, ctx, "")
			if _, err := s.AbandonExam(ctx, guest.Credential, guest.Exam.Summary.ID); err != nil {
				t.Fatal(err)
			}
			cmd := issue(t, s, m, ctx, guest.Credential)
			before, commits := d.data.clone(), d.commits
			switch failure {
			case "commit":
				d.commitFailure = true
			case "post_import_status":
				d.fail, d.failOnCall = "lock_latest", 2
			default:
				d.fail = failure
			}
			result, err := s.CompleteEmailSignIn(ctx, cmd)
			if !errors.Is(err, errStorage) || result.Credential != "" || result.Session.Kind != "" || !reflect.DeepEqual(before, d.data) || d.commits != commits || len(m.deliveries) != 1 {
				t.Fatalf("partial sign-in escaped: %v", err)
			}
		})
	}
}

func TestVerifiedIdentityRejectionCommitsConsumptionWithoutSession(t *testing.T) {
	s, d, m, ctx := fixture(t)
	cmd := issue(t, s, m, ctx, "")
	d.verifiedEmail = true // An existing verified address under another provider.
	commits := d.commits
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.Rejection != auth.RejectedOriginalMethod || result.Credential != "" || len(d.data.accounts) != 0 || len(d.data.sessions) != 0 || d.commits != commits+1 {
		t.Fatalf("identity rejection: rejection=%s err=%v", result.Rejection, err)
	}
	for _, challenge := range d.data.challenges {
		if challenge.UsedAt.IsZero() {
			t.Fatal("verified proof rejection did not consume the challenge")
		}
	}
}

func TestGuestProofCannotBeSubstitutedAtCompletion(t *testing.T) {
	s, d, m, ctx := fixture(t)
	seedSession(d, "guest-a", "session-a", "")
	seedSession(d, "guest-b", "session-b", "")
	cmd := issue(t, s, m, ctx, "guest-a")
	cmd.SessionCredential = "guest-b"
	before := d.data.clone()
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.Rejection != auth.RejectedVerification || !reflect.DeepEqual(before, d.data) || d.imports != 0 {
		t.Fatal("a different credential claimed the issuing guest's proof")
	}
}

func TestLinkIdentityListAndLogoutAreAccountScoped(t *testing.T) {
	s, d, m, ctx := fixture(t)
	seedSession(d, "account-cookie", "account-session", "account")
	seedSession(d, "other-cookie", "other-session", "account")
	seedSession(d, "guest-cookie", "guest-session", "")
	if _, err := s.Identities(ctx, "guest-cookie"); !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("guest identities: %v", err)
	}
	guestLink := issueCommand("guest-cookie")
	guestLink.Intent = auth.LinkEmail
	if _, err := s.IssueEmailCode(ctx, guestLink); !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("guest link issuance: %v", err)
	}
	if _, err := s.CompleteEmailLink(ctx, auth.CompleteEmailCommand{SessionCredential: "guest-cookie"}); !errors.Is(err, app.ErrUnauthenticated) {
		t.Fatalf("guest link completion: %v", err)
	}
	cmd := issueCommand("account-cookie")
	cmd.Intent = auth.LinkEmail
	if _, err := s.IssueEmailCode(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	verification := m.verification("account-cookie")
	wrong := verification
	wrong.Code = "invalid"
	result, err := s.CompleteEmailLink(ctx, wrong)
	if err != nil || result.Rejection != auth.RejectedVerification {
		t.Fatalf("link rejection: %v", err)
	}
	for _, challenge := range d.data.challenges {
		if challenge.FailedAttempts != 1 {
			t.Fatal("link rejection did not commit failed guess")
		}
	}
	before := d.data.clone()
	d.fail = "identities"
	if _, err := s.CompleteEmailLink(ctx, verification); !errors.Is(err, errStorage) || !reflect.DeepEqual(before, d.data) {
		t.Fatal("link committed despite failing its final identity read")
	}
	d.fail = ""
	result, err = s.CompleteEmailLink(ctx, verification)
	if err != nil || result.Rejection != "" || len(result.Identities) != 1 || result.Identities[0].Provider != "email" || len(d.data.accounts) != 1 || len(d.data.sessions) != 3 || d.imports != 0 {
		t.Fatalf("link: %+v %v", result, err)
	}
	identities, err := s.Identities(ctx, "account-cookie")
	if err != nil || len(identities) != 1 || *identities[0].DisplayEmail != cmd.Email {
		t.Fatalf("identities: %+v %v", identities, err)
	}
	for range 2 {
		if err := s.Logout(ctx, "account-cookie"); err != nil {
			t.Fatal(err)
		}
	}
	if storedSession(d, "account-cookie").RevokedAt.IsZero() || !storedSession(d, "other-cookie").RevokedAt.IsZero() || !storedSession(d, "guest-cookie").RevokedAt.IsZero() {
		t.Fatal("logout affected other sessions")
	}
	view, err := s.GetSession(ctx, "account-cookie")
	if err != nil || view.Kind != app.SignedOut {
		t.Fatalf("logout did not end access: %+v %v", view, err)
	}
}
