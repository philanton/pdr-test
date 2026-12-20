package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

var testTime = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
var errStorage = errors.New("storage unavailable")

// This fake reloads values instead of sharing mutable challenge/session pointers.
// It verifies service decisions; it cannot prove PostgreSQL locks or rollback.
type testStore struct {
	now            time.Time
	flows          map[Flow]Challenge
	issuances      map[string][]time.Time
	sessions       map[Digest]Session
	identities     map[string]EmailIdentity
	accounts       []Account
	verifiedEmails map[string]bool
	calls          []string
	fail           string
	onCall         func(string)
	wantContext    context.Context
}

func newTestStore() *testStore {
	return &testStore{now: testTime, flows: map[Flow]Challenge{}, issuances: map[string][]time.Time{}, sessions: map[Digest]Session{}, identities: map[string]EmailIdentity{}, verifiedEmails: map[string]bool{}}
}

func testService() Service {
	sequence := 0
	s, _ := NewService([]byte(strings.Repeat("k", 32)))
	s.newID = func() string { sequence++; return fmt.Sprintf("id-%d", sequence) }
	return s
}

func (f *testStore) call(ctx context.Context, operation string) error {
	f.calls = append(f.calls, operation)
	if f.onCall != nil {
		f.onCall(operation)
	}
	if f.wantContext != nil && ctx != f.wantContext {
		return errors.New("context replaced")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.fail == operation {
		return errStorage
	}
	return nil
}
func (f *testStore) Now(ctx context.Context) (time.Time, error) { return f.now, f.call(ctx, "now") }
func (f *testStore) LockSession(ctx context.Context, key Digest) (*Session, error) {
	if err := f.call(ctx, "lock_session"); err != nil {
		return nil, err
	}
	value, ok := f.sessions[key]
	if !ok {
		return nil, nil
	}
	return &value, nil
}
func (f *testStore) InsertSession(ctx context.Context, value Session) error {
	if err := f.call(ctx, "insert_session"); err != nil {
		return err
	}
	f.sessions[value.CredentialDigest] = value
	return nil
}
func (f *testStore) RevokeSession(ctx context.Context, id string, at time.Time) error {
	if err := f.call(ctx, "revoke_session"); err != nil {
		return err
	}
	for key, value := range f.sessions {
		if value.ID == id {
			value.RevokedAt = at
			f.sessions[key] = value
		}
	}
	return nil
}
func (f *testStore) LockEmailBudget(ctx context.Context, _ string) error {
	return f.call(ctx, "lock_budget")
}
func (f *testStore) LockFlow(ctx context.Context, flow Flow) (*Challenge, error) {
	if err := f.call(ctx, "lock_flow"); err != nil {
		return nil, err
	}
	value, ok := f.flows[flow]
	if !ok {
		return nil, nil
	}
	return &value, nil
}
func (f *testStore) SaveChallenge(ctx context.Context, value Challenge) error {
	if err := f.call(ctx, "save_challenge"); err != nil {
		return err
	}
	f.flows[value.Flow] = value
	return nil
}
func (f *testStore) InsertChallenge(ctx context.Context, value Challenge) error {
	if err := f.call(ctx, "insert_challenge"); err != nil {
		return err
	}
	f.flows[value.Flow] = value
	f.issuances[value.Email] = append(f.issuances[value.Email], value.CreatedAt)
	return nil
}
func (f *testStore) IssuancesSince(ctx context.Context, email string, since time.Time) ([]time.Time, error) {
	if err := f.call(ctx, "issuances"); err != nil {
		return nil, err
	}
	var result []time.Time
	for _, at := range f.issuances[email] {
		if at.After(since) {
			result = append(result, at)
		}
	}
	return result, nil
}
func (f *testStore) LockEmailIdentity(ctx context.Context, _ string) error {
	return f.call(ctx, "lock_identity")
}
func (f *testStore) EmailIdentity(ctx context.Context, email string) (*EmailIdentity, error) {
	if err := f.call(ctx, "identity"); err != nil {
		return nil, err
	}
	value, ok := f.identities[email]
	if !ok {
		return nil, nil
	}
	return &value, nil
}
func (f *testStore) InsertEmailIdentity(ctx context.Context, value EmailIdentity) error {
	if err := f.call(ctx, "insert_identity"); err != nil {
		return err
	}
	f.identities[value.Email] = value
	return nil
}
func (f *testStore) HasVerifiedEmail(ctx context.Context, email string) (bool, error) {
	return f.verifiedEmails[email], f.call(ctx, "verified_email")
}
func (f *testStore) InsertAccount(ctx context.Context, value Account) error {
	if err := f.call(ctx, "insert_account"); err != nil {
		return err
	}
	f.accounts = append(f.accounts, value)
	return nil
}
func (f *testStore) LockAccount(ctx context.Context, _ string) error {
	return f.call(ctx, "lock_account")
}
func (f *testStore) AccountEmailIdentity(ctx context.Context, accountID string) (*EmailIdentity, error) {
	if err := f.call(ctx, "account_identity"); err != nil {
		return nil, err
	}
	for _, value := range f.identities {
		if value.AccountID == accountID {
			return &value, nil
		}
	}
	return nil, nil
}

func addSession(f *testStore, credential, id, accountID string) {
	f.sessions[digest(credential)] = Session{ID: id, AccountID: accountID, CredentialDigest: digest(credential), CreatedAt: testTime.Add(-time.Hour), ExpiresAt: testTime.Add(time.Hour)}
}

func issue(t *testing.T, s Service, f *testStore, cmd IssueEmailCodeCommand) (IssueEmailCodeResult, Delivery) {
	t.Helper()
	result, delivery, err := s.IssueEmailCode(context.Background(), f, cmd)
	if err != nil || result.Rejection != "" {
		t.Fatalf("issue = %+v, %v", result, err)
	}
	return result, delivery
}

func signInCommand(delivery Delivery) CompleteEmailCommand {
	return CompleteEmailCommand{ChallengeID: delivery.ChallengeID, Code: delivery.Code(), BrowserBinding: "browser"}
}

func defaultIssue() IssueEmailCodeCommand {
	return IssueEmailCodeCommand{Email: " Learner@Example.COM ", BrowserBinding: "browser", Intent: SignIn}
}

func TestIssueCooldownNewestAndDelivery(t *testing.T) {
	s, f := testService(), newTestStore()
	first, delivery := issue(t, s, f, defaultIssue())
	if delivery.Email != "learner@example.com" || len(delivery.Code()) != 6 || !delivery.ExpiresAt.Equal(testTime.Add(10*time.Minute)) || !first.ResendAt.Equal(testTime.Add(time.Minute)) {
		t.Fatal("incorrect delivery metadata")
	}
	for _, char := range delivery.Code() {
		if char < '0' || char > '9' {
			t.Fatal("code must be numeric")
		}
	}
	encoded, err := json.Marshal(delivery)
	if err != nil || strings.Contains(string(encoded), delivery.Code()) || strings.Contains(fmt.Sprintf("%v %#v", delivery, delivery), delivery.Code()) {
		t.Fatal("delivery plaintext leaked in serialization or formatting")
	}
	challenge := f.flows[flowFor("browser", SignIn, nil)]
	if challenge.CodeDigest == digest(delivery.Code()) || challenge.CodeDigest != s.codeDigest(challenge.ID, delivery.Code()) {
		t.Fatal("code must use a challenge-bound keyed digest")
	}
	f.now = testTime.Add(time.Minute - time.Nanosecond)
	blocked, pending, err := s.IssueEmailCode(context.Background(), f, defaultIssue())
	if err != nil || blocked.Rejection != RejectedCooldown || pending.Code() != "" || len(f.issuances[delivery.Email]) != 1 {
		t.Fatalf("cooldown = %+v, %v", blocked, err)
	}
	f.now = testTime.Add(time.Minute)
	_, latest := issue(t, s, f, defaultIssue())
	old, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || old.Rejection != RejectedVerification {
		t.Fatalf("old challenge = %+v, %v", old, err)
	}
	current, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(latest))
	if err != nil || current.Rejection != "" || !current.AccountCreated {
		t.Fatalf("new challenge = %+v, %v", current, err)
	}
	replay, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(latest))
	if err != nil || replay.Rejection != RejectedVerification {
		t.Fatalf("single use = %+v, %v", replay, err)
	}
}

func TestIssuanceBudgetSharedAndRetained(t *testing.T) {
	s, f := testService(), newTestStore()
	for i := range 5 {
		cmd := defaultIssue()
		cmd.BrowserBinding = fmt.Sprintf("browser-%d", i)
		_, delivery := issue(t, s, f, cmd)
		verify := signInCommand(delivery)
		verify.BrowserBinding = cmd.BrowserBinding
		if i%2 == 0 {
			if result, err := s.CompleteEmailSignIn(context.Background(), f, verify); err != nil || result.Rejection != "" {
				t.Fatalf("consume = %+v %v", result, err)
			}
		} else {
			verify.Code = "incorrect"
			for range 5 {
				if _, err := s.CompleteEmailSignIn(context.Background(), f, verify); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.now = f.now.Add(time.Minute)
	}
	cmd := defaultIssue()
	cmd.BrowserBinding = "sixth-browser"
	result, pending, err := s.IssueEmailCode(context.Background(), f, cmd)
	if err != nil || result.Rejection != RejectedBudget || !result.RetryAt.Equal(testTime.Add(time.Hour)) || pending.Code() != "" {
		t.Fatalf("budget = %+v %v", result, err)
	}
	// Challenge cleanup cannot erase the issuance ledger.
	clear(f.flows)
	f.now = testTime.Add(time.Hour - time.Nanosecond)
	result, _, err = s.IssueEmailCode(context.Background(), f, cmd)
	if err != nil || result.Rejection != RejectedBudget {
		t.Fatalf("rolling boundary = %+v %v", result, err)
	}
	f.now = testTime.Add(time.Hour)
	issue(t, s, f, cmd)
}

func TestFailedGuessesPersistAndInvalidate(t *testing.T) {
	s, f := testService(), newTestStore()
	_, delivery := issue(t, s, f, defaultIssue())
	cmd := signInCommand(delivery)
	cmd.Code = "incorrect"
	flow := flowFor("browser", SignIn, nil)
	for attempt := 1; attempt <= 5; attempt++ {
		result, err := s.CompleteEmailSignIn(context.Background(), f, cmd)
		if err != nil || result.Rejection != RejectedVerification || f.flows[flow].FailedAttempts != attempt {
			t.Fatalf("attempt %d = %+v %v", attempt, result, err)
		}
	}
	result, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || result.Rejection != RejectedVerification || len(f.accounts) != 0 || len(f.issuances[delivery.Email]) != 1 {
		t.Fatalf("invalidated = %+v %v", result, err)
	}
}

func TestVerificationBindingsAndExpiry(t *testing.T) {
	for _, name := range []string{"browser", "purpose", "guest", "expiry", "revoked", "guest_expired"} {
		t.Run(name, func(t *testing.T) {
			s, f := testService(), newTestStore()
			addSession(f, "guest", "guest-id", "")
			cmd := defaultIssue()
			cmd.SessionCredential = "guest"
			_, delivery := issue(t, s, f, cmd)
			verify := signInCommand(delivery)
			verify.SessionCredential = "guest"
			switch name {
			case "browser":
				verify.BrowserBinding = "other-browser"
			case "guest":
				addSession(f, "other", "other-guest", "")
				verify.SessionCredential = "other"
			case "expiry":
				f.now = delivery.ExpiresAt
			case "revoked":
				value := f.sessions[digest("guest")]
				value.RevokedAt = f.now
				f.sessions[digest("guest")] = value
			case "guest_expired":
				value := f.sessions[digest("guest")]
				value.ExpiresAt = f.now
				f.sessions[digest("guest")] = value
			}
			var rejection Rejection
			var err error
			if name == "purpose" {
				result, e := s.CompleteEmailLink(context.Background(), f, verify)
				rejection, err = result.Rejection, e
			} else {
				result, e := s.CompleteEmailSignIn(context.Background(), f, verify)
				rejection, err = result.Rejection, e
			}
			if err != nil || rejection != RejectedVerification || len(f.accounts) != 0 {
				t.Fatalf("binding = %s %v", rejection, err)
			}
			if f.flows[flowFor("browser", SignIn, &Session{ID: "guest-id"})].FailedAttempts != 0 {
				t.Fatal("inaccessible challenge spent a guess")
			}
		})
	}
}

func TestSignInCreatesOrResolvesAndRotatesGuest(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			s, f := testService(), newTestStore()
			addSession(f, "guest", "guest-id", "")
			if existing {
				f.identities["learner@example.com"] = EmailIdentity{ID: "identity", AccountID: "existing-account", Email: "learner@example.com"}
			}
			cmd := defaultIssue()
			cmd.SessionCredential = "guest"
			_, delivery := issue(t, s, f, cmd)
			verify := signInCommand(delivery)
			verify.SessionCredential = "guest"
			result, err := s.CompleteEmailSignIn(context.Background(), f, verify)
			if err != nil || result.Rejection != "" || result.AccountCreated == existing || result.ProvenGuestSessionID != "guest-id" || result.Credential == "guest" || result.Credential == "" || result.Session.ID == "guest-id" {
				t.Fatalf("sign-in = %+v %v", result, err)
			}
			if existing && result.Session.AccountID != "existing-account" {
				t.Fatal("existing account changed")
			}
			if !result.Session.ExpiresAt.Equal(f.now.Add(30*24*time.Hour)) || f.sessions[digest("guest")].RevokedAt.IsZero() {
				t.Fatal("incorrect lifetime or rotation")
			}
			resolved, err := s.ResolveSession(context.Background(), f, SessionCommand{Credential: result.Credential})
			if err != nil || resolved.Session != result.Session || resolved.Credential != "" {
				t.Fatalf("resolve fresh = %+v %v", resolved, err)
			}
			retired, err := s.ResolveSession(context.Background(), f, SessionCommand{Credential: "guest"})
			if err != nil || retired.Rejection != RejectedSession {
				t.Fatalf("resolve retired = %+v %v", retired, err)
			}
		})
	}
}

func TestVerifiedEmailConflictOnlyAfterVerification(t *testing.T) {
	s, f := testService(), newTestStore()
	f.verifiedEmails["learner@example.com"] = true
	_, delivery := issue(t, s, f, defaultIssue())
	if contains(f.calls, "verified_email") || contains(f.calls, "identity") {
		t.Fatal("issuance queried account existence")
	}
	result, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || result.Rejection != RejectedOriginalMethod || len(f.accounts) != 0 || len(f.sessions) != 0 || f.flows[flowFor("browser", SignIn, nil)].UsedAt.IsZero() {
		t.Fatalf("conflict = %+v %v", result, err)
	}
	// An exact subject match wins over a display-email duplicate signal.
	f.now = f.now.Add(time.Minute)
	f.identities[delivery.Email] = EmailIdentity{ID: "id", AccountID: "account", Email: delivery.Email}
	_, delivery = issue(t, s, f, defaultIssue())
	result, err = s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || result.Rejection != "" || result.AccountCreated {
		t.Fatalf("exact identity = %+v %v", result, err)
	}
}

func TestLinkRequiresSameLiveAccountSession(t *testing.T) {
	for _, name := range []string{"accepted", "other_session", "revoked", "expired", "other_account", "already_linked", "slot_taken"} {
		t.Run(name, func(t *testing.T) {
			s, f := testService(), newTestStore()
			addSession(f, "account-token", "session-id", "account-id")
			cmd := defaultIssue()
			cmd.Intent = LinkEmail
			cmd.SessionCredential = "account-token"
			_, delivery := issue(t, s, f, cmd)
			verify := signInCommand(delivery)
			verify.SessionCredential = "account-token"
			expected := Rejection("")
			switch name {
			case "other_session":
				addSession(f, "other-token", "other-session", "account-id")
				verify.SessionCredential = "other-token"
				expected = RejectedVerification
			case "revoked":
				value := f.sessions[digest("account-token")]
				value.RevokedAt = f.now
				f.sessions[digest("account-token")] = value
				expected = RejectedVerification
			case "expired":
				value := f.sessions[digest("account-token")]
				value.ExpiresAt = testTime.Add(time.Minute)
				f.sessions[digest("account-token")] = value
				f.onCall = func(op string) {
					if op == "lock_account" {
						f.now = testTime.Add(time.Minute)
					}
				}
				expected = RejectedSession
			case "other_account":
				f.identities[delivery.Email] = EmailIdentity{ID: "existing", AccountID: "other-account", Email: delivery.Email}
				expected = RejectedIdentityConflict
			case "already_linked":
				f.identities[delivery.Email] = EmailIdentity{ID: "existing", AccountID: "account-id", Email: delivery.Email}
			case "slot_taken":
				f.identities["old@example.com"] = EmailIdentity{ID: "existing", AccountID: "account-id", Email: "old@example.com"}
				expected = RejectedIdentityConflict
			}
			result, err := s.CompleteEmailLink(context.Background(), f, verify)
			if err != nil || result.Rejection != expected || len(f.accounts) != 0 || contains(f.calls, "insert_session") || contains(f.calls, "revoke_session") {
				t.Fatalf("link = %+v %v", result, err)
			}
			if expected == "" && (result.AccountID != "account-id" || result.Email != delivery.Email || result.AlreadyLinked != (name == "already_linked")) {
				t.Fatalf("link result = %+v", result)
			}
		})
	}
}

func TestSessionExpiryAndLogout(t *testing.T) {
	s, f := testService(), newTestStore()
	addSession(f, "token", "session", "account")
	for _, credential := range []string{"", "missing"} {
		result, err := s.ResolveSession(context.Background(), f, SessionCommand{Credential: credential})
		if err != nil || result.Rejection != RejectedSession || len(f.sessions) != 1 {
			t.Fatalf("missing = %+v %v", result, err)
		}
	}
	f.now = testTime.Add(time.Hour)
	result, err := s.ResolveSession(context.Background(), f, SessionCommand{Credential: "token"})
	if err != nil || result.Rejection != RejectedSession {
		t.Fatalf("expiry = %+v %v", result, err)
	}
	for range 2 {
		if err := s.RevokeSession(context.Background(), f, SessionCommand{Credential: "token"}); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for _, op := range f.calls {
		if op == "revoke_session" {
			count++
		}
	}
	if count != 1 || len(f.sessions) != 1 {
		t.Fatal("logout must retain rows and write once")
	}
}

func TestStorageFailuresAndContext(t *testing.T) {
	for _, operation := range []string{"lock_session", "lock_budget", "lock_flow", "now", "issuances", "insert_challenge"} {
		t.Run("issue/"+operation, func(t *testing.T) {
			s, f := testService(), newTestStore()
			f.fail = operation
			cmd := defaultIssue()
			cmd.SessionCredential = "guest"
			addSession(f, "guest", "guest", "")
			result, pending, err := s.IssueEmailCode(context.Background(), f, cmd)
			if !errors.Is(err, errStorage) || result.ChallengeID != "" || pending.Code() != "" {
				t.Fatalf("failure = %+v %v", result, err)
			}
		})
	}
	for _, operation := range []string{"lock_flow", "now", "save_challenge", "lock_identity", "identity", "verified_email", "insert_account", "insert_identity", "insert_session", "revoke_session"} {
		t.Run("complete/"+operation, func(t *testing.T) {
			s, f := testService(), newTestStore()
			addSession(f, "guest", "guest", "")
			cmd := defaultIssue()
			cmd.SessionCredential = "guest"
			_, delivery := issue(t, s, f, cmd)
			f.fail = operation
			verify := signInCommand(delivery)
			verify.SessionCredential = "guest"
			result, err := s.CompleteEmailSignIn(context.Background(), f, verify)
			if !errors.Is(err, errStorage) || result.Credential != "" {
				t.Fatalf("failure = %+v %v", result, err)
			}
		})
	}
	s, f := testService(), newTestStore()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), struct{}{}, "request"))
	defer cancel()
	f.wantContext = ctx
	result, delivery, err := s.IssueEmailCode(ctx, f, defaultIssue())
	if err != nil || result.Rejection != "" {
		t.Fatal(err)
	}
	if _, err := s.CompleteEmailSignIn(ctx, f, signInCommand(delivery)); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, _, err := s.IssueEmailCode(ctx, f, defaultIssue()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}

func TestClockSampledAfterLocks(t *testing.T) {
	s, f := testService(), newTestStore()
	f.onCall = func(operation string) {
		if operation == "lock_flow" {
			f.now = testTime.Add(2 * time.Minute)
		}
	}
	_, delivery := issue(t, s, f, defaultIssue())
	if !delivery.IssuedAt.Equal(testTime.Add(2 * time.Minute)) {
		t.Fatal("issuance used time before lock")
	}
	f.onCall = func(operation string) {
		if operation == "lock_flow" {
			f.now = delivery.ExpiresAt
		}
	}
	result, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || result.Rejection != RejectedVerification {
		t.Fatalf("post-lock expiry = %+v %v", result, err)
	}
}

func TestInvalidInputsAndStoredState(t *testing.T) {
	for _, email := range []string{"", "not-email", "Name <a@example.com>", "a@example.com\r\nBcc: b@example.com"} {
		s, f := testService(), newTestStore()
		cmd := defaultIssue()
		cmd.Email = email
		if _, _, err := s.IssueEmailCode(context.Background(), f, cmd); !errors.Is(err, ErrInvalid) || len(f.calls) != 0 {
			t.Fatalf("email validation = %v", err)
		}
	}
	s, f := testService(), newTestStore()
	_, delivery := issue(t, s, f, defaultIssue())
	flow := flowFor("browser", SignIn, nil)
	value := f.flows[flow]
	value.FailedAttempts = -1
	f.flows[flow] = value
	if _, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery)); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("stored state = %v", err)
	}
	s.codeKey = nil
	if _, _, err := s.IssueEmailCode(context.Background(), f, defaultIssue()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing key = %v", err)
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// The transaction harness releases the budget lock only after the operation,
// modeling the adapter contract without adding transaction APIs to auth.
type serializedIssueStore struct {
	*testStore
	budgetLock sync.Mutex
}

func (f *serializedIssueStore) LockEmailBudget(ctx context.Context, email string) error {
	f.budgetLock.Lock()
	return f.testStore.LockEmailBudget(ctx, email)
}

func TestConcurrentIssuancesRespectSharedBudgetContract(t *testing.T) {
	s := testService()
	f := &serializedIssueStore{testStore: newTestStore()}
	results := make(chan IssueEmailCodeResult, 20)
	errors := make(chan error, 20)
	var workers sync.WaitGroup
	for i := range 20 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			cmd := defaultIssue()
			cmd.BrowserBinding = fmt.Sprintf("browser-%d", i)
			result, _, err := s.IssueEmailCode(context.Background(), f, cmd)
			f.budgetLock.Unlock() // Application ends the transaction here.
			results <- result
			errors <- err
		}()
	}
	workers.Wait()
	close(results)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	accepted, limited := 0, 0
	for result := range results {
		switch result.Rejection {
		case "":
			accepted++
		case RejectedBudget:
			limited++
		default:
			t.Fatalf("unexpected decision %s", result.Rejection)
		}
	}
	if accepted != 5 || limited != 15 || len(f.issuances["learner@example.com"]) != 5 {
		t.Fatalf("accepted=%d limited=%d", accepted, limited)
	}
}

func TestAddressEditSupersedesFlowAndPurposeSharesBudget(t *testing.T) {
	s, f := testService(), newTestStore()
	_, first := issue(t, s, f, defaultIssue())
	f.now = f.now.Add(time.Minute)
	cmd := defaultIssue()
	cmd.Email = "different@example.com"
	_, latest := issue(t, s, f, cmd)
	result, err := s.CompleteEmailSignIn(context.Background(), f, signInCommand(first))
	if err != nil || result.Rejection != RejectedVerification {
		t.Fatalf("edited flow = %+v %v", result, err)
	}
	result, err = s.CompleteEmailSignIn(context.Background(), f, signInCommand(latest))
	if err != nil || result.Rejection != "" {
		t.Fatalf("latest flow = %+v %v", result, err)
	}
	addSession(f, "account", "account-session", "account-id")
	for i := range 4 {
		cmd = defaultIssue()
		cmd.Intent = LinkEmail
		cmd.SessionCredential = "account"
		cmd.BrowserBinding = fmt.Sprintf("link-%d", i)
		issue(t, s, f, cmd)
	}
	cmd.BrowserBinding = "over-budget"
	limited, _, err := s.IssueEmailCode(context.Background(), f, cmd)
	if err != nil || limited.Rejection != RejectedBudget {
		t.Fatalf("purpose budget = %+v %v", limited, err)
	}
}

func TestFailedGuessSaveErrorRequiresRollback(t *testing.T) {
	s, f := testService(), newTestStore()
	_, delivery := issue(t, s, f, defaultIssue())
	f.fail = "save_challenge"
	cmd := signInCommand(delivery)
	cmd.Code = "incorrect"
	result, err := s.CompleteEmailSignIn(context.Background(), f, cmd)
	if !errors.Is(err, errStorage) || result.Rejection != "" || f.flows[flowFor("browser", SignIn, nil)].FailedAttempts != 0 {
		t.Fatalf("failed save = %+v %v", result, err)
	}
}

func TestLinkStorageFailures(t *testing.T) {
	for _, operation := range []string{"lock_session", "lock_flow", "now", "save_challenge", "lock_identity", "lock_account", "identity", "account_identity", "insert_identity"} {
		t.Run(operation, func(t *testing.T) {
			s, f := testService(), newTestStore()
			addSession(f, "account", "session-id", "account-id")
			cmd := defaultIssue()
			cmd.Intent = LinkEmail
			cmd.SessionCredential = "account"
			_, delivery := issue(t, s, f, cmd)
			f.fail = operation
			verify := signInCommand(delivery)
			verify.SessionCredential = "account"
			result, err := s.CompleteEmailLink(context.Background(), f, verify)
			if !errors.Is(err, errStorage) || result.AccountID != "" {
				t.Fatalf("link storage = %+v %v", result, err)
			}
		})
	}
}
