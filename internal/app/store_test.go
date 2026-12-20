package app_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

var errStorage = errors.New("storage failure")
var epoch = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type state struct {
	sessions   map[auth.Digest]auth.Session
	challenges map[auth.Flow]auth.Challenge
	issuances  map[string][]time.Time
	accounts   map[string]auth.Account
	identities map[string]auth.EmailIdentity
	exams      map[string]trainer.ExamSnapshot
	practice   map[string]trainer.PracticeSnapshot
}

func (d state) clone() state {
	copy := state{sessions: maps.Clone(d.sessions), challenges: maps.Clone(d.challenges),
		issuances: maps.Clone(d.issuances), accounts: maps.Clone(d.accounts), identities: maps.Clone(d.identities),
		exams: maps.Clone(d.exams), practice: maps.Clone(d.practice)}
	for id, exam := range copy.exams {
		copy.exams[id] = cloneExam(exam)
	}
	for email, issuance := range copy.issuances {
		copy.issuances[email] = slices.Clone(issuance)
	}
	return copy
}

func cloneExam(exam trainer.ExamSnapshot) trainer.ExamSnapshot {
	exam.Slots = slices.Clone(exam.Slots)
	for i := range exam.Slots {
		if answer := exam.Slots[i].Answer; answer != nil {
			copy := *answer
			exam.Slots[i].Answer = &copy
		}
	}
	if exam.End != nil {
		copy := *exam.End
		exam.End = &copy
	}
	return exam
}

// The pool and transaction handles are deliberately distinct. A transaction
// works on a deep copy and publishes it only on commit, including writes which
// return an injected failure AFTER mutating transaction state.
type database struct {
	data          state
	catalog       trainer.Catalog
	now           time.Time
	wantContext   context.Context
	fail          string
	failOnCall    int
	failCalls     int
	commitFailure bool
	inside        bool
	begins        int
	commits       int
	rollbacks     int
	directReads   int
	imports       int
	calls         []string
	changes       []trainer.ExamChange
	afterLockExam func()
	verifiedEmail bool
}

type transaction struct {
	db     *database
	data   state
	active bool
	locks  map[string]bool
}

var _ app.Store = (*database)(nil)
var _ app.TxStore = (*transaction)(nil)

func (tx *transaction) ImageMetadata(ctx context.Context, id string) (trainer.ImageMetadata, error) {
	return trainer.ImageMetadata{}, trainer.ErrNotFound
}
func (tx *transaction) ExamHasImage(ctx context.Context, owner trainer.Owner, id string) (bool, error) {
	return false, nil
}

func newDatabase() *database {
	d := &database{now: epoch, catalog: trainer.Catalog{BankVersionID: "bank", Topics: []trainer.Topic{{ID: "topic", Number: 1, Title: "Synthetic"}}},
		data: state{sessions: map[auth.Digest]auth.Session{}, challenges: map[auth.Flow]auth.Challenge{}, issuances: map[string][]time.Time{},
			accounts: map[string]auth.Account{}, identities: map[string]auth.EmailIdentity{}, exams: map[string]trainer.ExamSnapshot{}, practice: map[string]trainer.PracticeSnapshot{}}}
	for i := 1; i <= 25; i++ {
		d.catalog.Questions = append(d.catalog.Questions, trainer.QuestionData{
			Question: trainer.Question{ID: fmt.Sprintf("q-%02d", i), BankVersionID: "bank", TopicID: "topic", Position: i, OptionCount: 2, CorrectAnswerPosition: 2},
			Content:  trainer.QuestionContent{Prompt: "Synthetic question", Options: []trainer.AnswerOption{{Position: 1, Text: "First"}, {Position: 2, Text: "Second"}}},
		})
	}
	return d
}

func (d *database) call(ctx context.Context, name string) error {
	d.calls = append(d.calls, name)
	if d.wantContext != nil && ctx != d.wantContext {
		return errors.New("request context was replaced")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.fail == name {
		d.failCalls++
		if d.failOnCall == 0 || d.failCalls == d.failOnCall {
			return errStorage
		}
	}
	return nil
}

func (d *database) WithinTx(ctx context.Context, fn func(app.TxStore) error) error {
	if err := d.call(ctx, "begin"); err != nil {
		return err
	}
	if d.inside {
		return errors.New("nested transaction")
	}
	d.begins++
	d.inside = true
	tx := &transaction{db: d, data: d.data.clone(), active: true, locks: map[string]bool{}}
	defer func() { d.inside = false; tx.active = false }()
	if err := fn(tx); err != nil {
		d.rollbacks++
		return err
	}
	if err := ctx.Err(); err != nil {
		d.rollbacks++
		return err
	}
	if d.commitFailure {
		d.rollbacks++
		return errStorage
	}
	d.data = tx.data
	d.commits++
	return nil
}

func (tx *transaction) call(ctx context.Context, name string) error {
	if !tx.active || !tx.db.inside {
		return errors.New("transaction handle escaped its scope")
	}
	return tx.db.call(ctx, name)
}

func question(catalog trainer.Catalog, id string) (trainer.QuestionData, error) {
	for _, q := range catalog.Questions {
		if q.Question.ID == id {
			return q, nil
		}
	}
	return trainer.QuestionData{}, trainer.ErrNotFound
}

func (d *database) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	if d.inside {
		return trainer.QuestionData{}, errors.New("pool read inside transaction")
	}
	d.directReads++
	if err := d.call(ctx, "pool_question"); err != nil {
		return trainer.QuestionData{}, err
	}
	return question(d.catalog, id)
}

func (tx *transaction) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	if err := tx.call(ctx, "question"); err != nil {
		return trainer.QuestionData{}, err
	}
	return question(tx.db.catalog, id)
}

func (tx *transaction) Now(ctx context.Context) (time.Time, error) {
	if err := tx.call(ctx, "now"); err != nil {
		return time.Time{}, err
	}
	return tx.db.now, nil
}

func (tx *transaction) LockSession(ctx context.Context, digest auth.Digest) (*auth.Session, error) {
	if err := tx.call(ctx, "lock_session"); err != nil {
		return nil, err
	}
	session, ok := tx.data.sessions[digest]
	if !ok {
		return nil, nil
	}
	tx.locks["session:"+session.ID] = true
	return &session, nil
}

func (tx *transaction) InsertSession(ctx context.Context, session auth.Session) error {
	tx.data.sessions[session.CredentialDigest] = session
	tx.locks["session:"+session.ID] = true
	return tx.call(ctx, "insert_session")
}

func (tx *transaction) RevokeSession(ctx context.Context, id string, at time.Time) error {
	if !tx.locks["session:"+id] {
		return errors.New("revocation without session lock")
	}
	for digest, session := range tx.data.sessions {
		if session.ID == id {
			session.RevokedAt = at
			tx.data.sessions[digest] = session
		}
	}
	return tx.call(ctx, "revoke_session")
}

func (tx *transaction) LockFlow(ctx context.Context, flow auth.Flow) (*auth.Challenge, error) {
	if err := tx.call(ctx, "lock_flow"); err != nil {
		return nil, err
	}
	challenge, ok := tx.data.challenges[flow]
	if !ok {
		return nil, nil
	}
	return &challenge, nil
}

func (tx *transaction) SaveChallenge(ctx context.Context, challenge auth.Challenge) error {
	tx.data.challenges[challenge.Flow] = challenge
	return tx.call(ctx, "save_challenge")
}

func (tx *transaction) InsertChallenge(ctx context.Context, challenge auth.Challenge) error {
	tx.data.challenges[challenge.Flow] = challenge
	tx.data.issuances[challenge.Email] = append(tx.data.issuances[challenge.Email], challenge.CreatedAt)
	return tx.call(ctx, "insert_challenge")
}

func (tx *transaction) LockEmailBudget(ctx context.Context, email string) error {
	return tx.call(ctx, "lock_budget")
}

func (tx *transaction) IssuancesSince(ctx context.Context, email string, cutoff time.Time) ([]time.Time, error) {
	if err := tx.call(ctx, "issuances"); err != nil {
		return nil, err
	}
	var result []time.Time
	for _, at := range tx.data.issuances[email] {
		if at.After(cutoff) {
			result = append(result, at)
		}
	}
	return result, nil
}

func (tx *transaction) LockEmailIdentity(ctx context.Context, email string) error {
	return tx.call(ctx, "lock_identity")
}

func (tx *transaction) EmailIdentity(ctx context.Context, email string) (*auth.EmailIdentity, error) {
	if err := tx.call(ctx, "email_identity"); err != nil {
		return nil, err
	}
	identity, ok := tx.data.identities[email]
	if !ok {
		return nil, nil
	}
	return &identity, nil
}

func (tx *transaction) InsertEmailIdentity(ctx context.Context, identity auth.EmailIdentity) error {
	tx.data.identities[identity.Email] = identity
	return tx.call(ctx, "insert_identity")
}

func (tx *transaction) HasVerifiedEmail(ctx context.Context, email string) (bool, error) {
	err := tx.call(ctx, "has_verified_email")
	return tx.db.verifiedEmail, err
}

func (tx *transaction) InsertAccount(ctx context.Context, account auth.Account) error {
	tx.data.accounts[account.ID] = account
	return tx.call(ctx, "insert_account")
}

func (tx *transaction) LockAccount(ctx context.Context, id string) error {
	return tx.call(ctx, "lock_account")
}

func (tx *transaction) AccountEmailIdentity(ctx context.Context, accountID string) (*auth.EmailIdentity, error) {
	if err := tx.call(ctx, "account_email"); err != nil {
		return nil, err
	}
	for _, identity := range tx.data.identities {
		if identity.AccountID == accountID {
			return &identity, nil
		}
	}
	return nil, nil
}

func (tx *transaction) AccountIdentities(ctx context.Context, accountID string) ([]auth.IdentityView, error) {
	if err := tx.call(ctx, "identities"); err != nil {
		return nil, err
	}
	result := []auth.IdentityView{}
	for _, identity := range tx.data.identities {
		if identity.AccountID == accountID {
			email := identity.Email
			result = append(result, auth.IdentityView{Provider: "email", DisplayEmail: &email})
		}
	}
	return result, nil
}

func ownerKey(owner trainer.Owner) string {
	if owner.AccountID != "" {
		return "account:" + owner.AccountID
	}
	return "session:" + owner.GuestSessionID
}

func (tx *transaction) LockOwner(ctx context.Context, owner trainer.Owner) error {
	key := ownerKey(owner)
	if err := tx.call(ctx, "lock_owner:"+key); err != nil {
		return err
	}
	// For a guest this is the SAME session-row lock as auth's LockSession,
	// retained even after rotation writes RevokedAt in this transaction.
	tx.locks[key] = true
	return nil
}

func (tx *transaction) LockExam(ctx context.Context, owner trainer.Owner, id string) (trainer.ExamSnapshot, error) {
	if err := tx.call(ctx, "lock_exam"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	if tx.db.afterLockExam != nil {
		tx.db.afterLockExam()
	}
	exam, ok := tx.data.exams[id]
	if !ok || exam.Owner != owner {
		return trainer.ExamSnapshot{}, trainer.ErrNotFound
	}
	tx.locks["exam:"+id] = true
	return cloneExam(exam), nil
}

func (tx *transaction) LockActiveExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	if err := tx.call(ctx, "lock_active"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	if !tx.locks[ownerKey(owner)] {
		return trainer.ExamSnapshot{}, errors.New("active lookup without owner lock")
	}
	for _, exam := range tx.data.exams {
		if exam.Owner == owner && exam.End == nil {
			tx.locks["exam:"+exam.ID] = true
			return cloneExam(exam), nil
		}
	}
	return trainer.ExamSnapshot{}, trainer.ErrNotFound
}

func (tx *transaction) LockLatestEndedExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	if err := tx.call(ctx, "lock_latest"); err != nil {
		return trainer.ExamSnapshot{}, err
	}
	var latest trainer.ExamSnapshot
	for _, exam := range tx.data.exams {
		if exam.Owner == owner && exam.End != nil && (latest.ID == "" || exam.End.EndedAt.After(latest.End.EndedAt) || (exam.End.EndedAt.Equal(latest.End.EndedAt) && exam.ID > latest.ID)) {
			latest = exam
		}
	}
	if latest.ID == "" {
		return trainer.ExamSnapshot{}, trainer.ErrNotFound
	}
	tx.locks["exam:"+latest.ID] = true
	return cloneExam(latest), nil
}

func (tx *transaction) InsertExam(ctx context.Context, exam trainer.ExamSnapshot) error {
	if !tx.locks[ownerKey(exam.Owner)] {
		return errors.New("exam insertion without owner lock")
	}
	for _, existing := range tx.data.exams {
		if existing.Owner == exam.Owner && existing.End == nil {
			return trainer.ErrConflict
		}
	}
	tx.data.exams[exam.ID] = cloneExam(exam)
	return tx.call(ctx, "insert_exam")
}

func (tx *transaction) SaveExam(ctx context.Context, id string, change trainer.ExamChange) error {
	if !tx.locks["exam:"+id] {
		return errors.New("exam write without lock")
	}
	exam := tx.data.exams[id]
	if change.Answer != nil {
		for i := range exam.Slots {
			if exam.Slots[i].AttemptID == change.Answer.AttemptID {
				answer := change.Answer.Answer
				exam.Slots[i].Answer = &answer
			}
		}
	}
	if change.End != nil {
		end := *change.End
		exam.End = &end
	}
	tx.data.exams[id] = exam
	tx.db.changes = append(tx.db.changes, change)
	return tx.call(ctx, "save_exam")
}

func (tx *transaction) TransferEndedGuestExams(ctx context.Context, guestSessionID, accountID string) error {
	if !tx.locks["session:"+guestSessionID] {
		return errors.New("guest transfer without shared session lock")
	}
	for id, exam := range tx.data.exams {
		if exam.Owner.GuestSessionID == guestSessionID && exam.End != nil {
			exam.Owner = trainer.Owner{AccountID: accountID}
			tx.data.exams[id] = exam
		}
	}
	tx.db.imports++
	return tx.call(ctx, "transfer_guest")
}

func (tx *transaction) LockDueExams(ctx context.Context, limit int) ([]trainer.ExamSnapshot, error) {
	if err := tx.call(ctx, "lock_due"); err != nil {
		return nil, err
	}
	var result []trainer.ExamSnapshot
	ids := slices.Sorted(maps.Keys(tx.data.exams))
	for _, id := range ids {
		exam := tx.data.exams[id]
		if exam.End == nil && !tx.db.now.Before(exam.StartedAt.Add(trainer.ExamDuration)) && len(result) < limit {
			tx.locks["exam:"+id] = true
			result = append(result, cloneExam(exam))
		}
	}
	return result, nil
}

func (tx *transaction) ActiveCatalog(ctx context.Context) (trainer.Catalog, error) {
	err := tx.call(ctx, "catalog")
	return tx.db.catalog, err
}

func (tx *transaction) LockPractice(ctx context.Context, accountID, id string) (*trainer.PracticeSnapshot, error) {
	if err := tx.call(ctx, "lock_practice"); err != nil {
		return nil, err
	}
	tx.locks["practice:"+id] = true
	for _, exam := range tx.data.exams {
		for _, slot := range exam.Slots {
			if slot.AttemptID == id {
				return nil, trainer.ErrNotFound
			}
		}
	}
	saved, ok := tx.data.practice[id]
	if !ok {
		return nil, nil
	}
	if saved.AccountID != accountID {
		return nil, trainer.ErrNotFound
	}
	return &saved, nil
}

func (tx *transaction) InsertPractice(ctx context.Context, snapshot trainer.PracticeSnapshot) error {
	if !tx.locks["practice:"+snapshot.ID] {
		return errors.New("practice write without lock")
	}
	tx.data.practice[snapshot.ID] = snapshot
	return tx.call(ctx, "insert_practice")
}

func (tx *transaction) SubmittedAnswers(ctx context.Context, accountID, bankVersionID, topicID string) ([]trainer.Attempt, error) {
	if err := tx.call(ctx, "history"); err != nil {
		return nil, err
	}
	var result []trainer.Attempt
	appendAnswer := func(id, questionID string, answer trainer.Answer) {
		q, err := question(tx.db.catalog, questionID)
		if err != nil || q.Question.BankVersionID != bankVersionID || (topicID != "" && q.Question.TopicID != topicID) {
			return
		}
		result = append(result, trainer.Attempt{ID: id, QuestionID: questionID, Feedback: trainer.Feedback{
			AnswerPosition: answer.AnswerPosition, CorrectAnswerPosition: q.Question.CorrectAnswerPosition,
			Correct: answer.AnswerPosition == q.Question.CorrectAnswerPosition, Unsure: answer.Unsure, SubmittedAt: answer.SubmittedAt,
		}})
	}
	for _, exam := range tx.data.exams {
		if exam.Owner.AccountID == accountID {
			for _, slot := range exam.Slots {
				if slot.Answer != nil {
					appendAnswer(slot.AttemptID, slot.Question.Question.ID, *slot.Answer)
				}
			}
		}
	}
	for _, attempt := range tx.data.practice {
		if attempt.AccountID == accountID {
			appendAnswer(attempt.ID, attempt.QuestionID, attempt.Answer)
		}
	}
	return result, nil
}

type sender struct {
	t          *testing.T
	db         *database
	deliveries []auth.Delivery
	fail       bool
}

func (s *sender) Send(ctx context.Context, delivery auth.Delivery) error {
	s.t.Helper()
	if s.db.inside {
		s.t.Fatal("mail sent before commit")
	}
	found := false
	for _, challenge := range s.db.data.challenges {
		if challenge.ID == delivery.ChallengeID {
			found = true
		}
	}
	if !found {
		s.t.Fatal("mail sent for uncommitted issuance")
	}
	if err := s.db.call(ctx, "send"); err != nil {
		return err
	}
	s.deliveries = append(s.deliveries, delivery)
	if s.fail {
		return errStorage
	}
	return nil
}

func fixture(t *testing.T) (*app.Service, *database, *sender, context.Context) {
	t.Helper()
	d := newDatabase()
	a, err := auth.NewService(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	m := &sender{t: t, db: d}
	ctx := context.WithValue(context.Background(), struct{}{}, "request")
	d.wantContext = ctx
	return app.New(d, a, m), d, m, ctx
}

func seedSession(d *database, credential, id, accountID string) {
	digest := auth.Digest(sha256.Sum256([]byte(credential)))
	d.data.sessions[digest] = auth.Session{ID: id, AccountID: accountID, CredentialDigest: digest, CreatedAt: epoch, ExpiresAt: epoch.Add(7 * 24 * time.Hour)}
	if accountID != "" {
		d.data.accounts[accountID] = auth.Account{ID: accountID, CreatedAt: epoch}
	}
}

func storedSession(d *database, credential string) auth.Session {
	return d.data.sessions[auth.Digest(sha256.Sum256([]byte(credential)))]
}
