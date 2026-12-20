package postgres

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/philanton/pdr-test/internal/auth"
)

func (s *txStore) LockSession(ctx context.Context, digest auth.Digest) (*auth.Session, error) {
	if err := s.lockKey(ctx, "session:"+hex.EncodeToString(digest[:])); err != nil {
		return nil, err
	}
	var session auth.Session
	var stored []byte
	var revoked *time.Time
	err := s.tx.QueryRow(ctx, `SELECT id::text, COALESCE(account_id::text, ''), token_digest, created_at, expires_at, revoked_at
        FROM sessions WHERE token_digest=$1 FOR UPDATE`, digest[:]).Scan(
		&session.ID, &session.AccountID, &stored, &session.CreatedAt, &session.ExpiresAt, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	copy(session.CredentialDigest[:], stored)
	if revoked != nil {
		session.RevokedAt = *revoked
	}
	return &session, nil
}

func (s *txStore) InsertSession(ctx context.Context, session auth.Session) error {
	_, err := s.tx.Exec(ctx, `INSERT INTO sessions (id,account_id,token_digest,created_at,expires_at,revoked_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		session.ID, optionalID(session.AccountID), session.CredentialDigest[:], session.CreatedAt, session.ExpiresAt, optionalTime(session.RevokedAt))
	return storageError(err)
}

func (s *txStore) RevokeSession(ctx context.Context, id string, at time.Time) error {
	_, err := s.tx.Exec(ctx, `UPDATE sessions SET revoked_at=COALESCE(revoked_at,$2) WHERE id=$1`, id, at)
	return storageError(err)
}

func (s *txStore) LockEmailBudget(ctx context.Context, email string) error {
	return s.lockKey(ctx, "email-budget:"+email)
}
func (s *txStore) LockEmailIdentity(ctx context.Context, email string) error {
	return s.lockKey(ctx, "email-identity:"+email)
}

func (s *txStore) LockFlow(ctx context.Context, flow auth.Flow) (*auth.Challenge, error) {
	key := fmt.Sprintf("flow:%x:%s:%s", flow.BrowserDigest, flow.Intent, flow.SessionID)
	if err := s.lockKey(ctx, key); err != nil {
		return nil, err
	}
	c := auth.Challenge{Flow: flow}
	var code []byte
	var used *time.Time
	err := s.tx.QueryRow(ctx, `SELECT id::text,email,code_digest,created_at,expires_at,used_at,failed_attempts
        FROM email_code_challenges WHERE browser_binding_digest=$1 AND intent=$2 AND session_id IS NOT DISTINCT FROM $3::uuid
        FOR UPDATE`, flow.BrowserDigest[:], string(flow.Intent), optionalID(flow.SessionID)).Scan(
		&c.ID, &c.Email, &code, &c.CreatedAt, &c.ExpiresAt, &used, &c.FailedAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	copy(c.CodeDigest[:], code)
	if used != nil {
		c.UsedAt = *used
	}
	return &c, nil
}

func (s *txStore) SaveChallenge(ctx context.Context, c auth.Challenge) error {
	tag, err := s.tx.Exec(ctx, `UPDATE email_code_challenges SET failed_attempts=$2,used_at=$3
        WHERE id=$1 AND browser_binding_digest=$4 AND intent=$5 AND session_id IS NOT DISTINCT FROM $6::uuid`,
		c.ID, c.FailedAttempts, optionalTime(c.UsedAt), c.Flow.BrowserDigest[:], string(c.Flow.Intent), optionalID(c.Flow.SessionID))
	return requireRow(tag, err)
}

func (s *txStore) InsertChallenge(ctx context.Context, c auth.Challenge) error {
	_, err := s.tx.Exec(ctx, `INSERT INTO email_code_challenges
        (id,email,code_digest,browser_binding_digest,intent,session_id,created_at,expires_at,used_at,failed_attempts)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
        ON CONFLICT (browser_binding_digest,intent,session_id) DO UPDATE SET
        id=EXCLUDED.id,email=EXCLUDED.email,code_digest=EXCLUDED.code_digest,created_at=EXCLUDED.created_at,
        expires_at=EXCLUDED.expires_at,used_at=EXCLUDED.used_at,failed_attempts=EXCLUDED.failed_attempts`,
		c.ID, c.Email, c.CodeDigest[:], c.Flow.BrowserDigest[:], string(c.Flow.Intent), optionalID(c.Flow.SessionID),
		c.CreatedAt, c.ExpiresAt, optionalTime(c.UsedAt), c.FailedAttempts)
	if err != nil {
		return storageError(err)
	}
	_, err = s.tx.Exec(ctx, `INSERT INTO email_code_issuances (challenge_id,email,issued_at) VALUES ($1,$2,$3)`, c.ID, c.Email, c.CreatedAt)
	return storageError(err)
}

func (s *txStore) IssuancesSince(ctx context.Context, email string, cutoff time.Time) ([]time.Time, error) {
	rows, err := s.tx.Query(ctx, `SELECT issued_at FROM email_code_issuances WHERE email=$1 AND issued_at>$2 ORDER BY issued_at`, email, cutoff)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var result []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			return nil, err
		}
		result = append(result, at)
	}
	return result, storageError(rows.Err())
}

func (s *txStore) EmailIdentity(ctx context.Context, email string) (*auth.EmailIdentity, error) {
	var identity auth.EmailIdentity
	err := s.tx.QueryRow(ctx, `SELECT id::text,account_id::text,subject,created_at FROM account_identities WHERE provider='email' AND subject=$1`, email).
		Scan(&identity.ID, &identity.AccountID, &identity.Email, &identity.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	return &identity, nil
}

func (s *txStore) AccountEmailIdentity(ctx context.Context, accountID string) (*auth.EmailIdentity, error) {
	var identity auth.EmailIdentity
	err := s.tx.QueryRow(ctx, `SELECT id::text,account_id::text,subject,created_at FROM account_identities WHERE provider='email' AND account_id=$1`, accountID).
		Scan(&identity.ID, &identity.AccountID, &identity.Email, &identity.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	return &identity, nil
}

func (s *txStore) HasVerifiedEmail(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := s.tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account_identities WHERE display_email=$1 OR (provider='email' AND subject=$1))`, email).Scan(&exists)
	return exists, storageError(err)
}

func (s *txStore) InsertAccount(ctx context.Context, account auth.Account) error {
	_, err := s.tx.Exec(ctx, `INSERT INTO accounts (id,created_at) VALUES ($1,$2)`, account.ID, account.CreatedAt)
	return storageError(err)
}

func (s *txStore) InsertEmailIdentity(ctx context.Context, identity auth.EmailIdentity) error {
	_, err := s.tx.Exec(ctx, `INSERT INTO account_identities (id,account_id,provider,subject,display_email,created_at) VALUES ($1,$2,'email',$3,$3,$4)`,
		identity.ID, identity.AccountID, identity.Email, identity.CreatedAt)
	return storageError(err)
}

func (s *txStore) LockAccount(ctx context.Context, accountID string) error {
	var id string
	return storageError(s.tx.QueryRow(ctx, `SELECT id::text FROM accounts WHERE id=$1 FOR UPDATE`, accountID).Scan(&id))
}

func (s *txStore) AccountIdentities(ctx context.Context, accountID string) ([]auth.IdentityView, error) {
	rows, err := s.tx.Query(ctx, `SELECT provider,display_email FROM account_identities WHERE account_id=$1 ORDER BY provider`, accountID)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	result := []auth.IdentityView{}
	for rows.Next() {
		var identity auth.IdentityView
		if err := rows.Scan(&identity.Provider, &identity.DisplayEmail); err != nil {
			return nil, err
		}
		result = append(result, identity)
	}
	return result, storageError(rows.Err())
}
