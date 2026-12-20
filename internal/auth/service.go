// Package auth owns authentication decisions and writes in caller-owned transactions.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
)

const (
	CodeLifetime           = 10 * time.Minute
	ResendCooldown         = time.Minute
	GuestSessionLifetime   = 7 * 24 * time.Hour
	AccountSessionLifetime = 30 * 24 * time.Hour
	MaxFailedAttempts      = 5
	MaxHourlyIssuances     = 5
)

var (
	ErrInvalid      = errors.New("invalid authentication input")
	ErrInvalidState = errors.New("invalid stored authentication state")
)

// Service never begins or ends transactions. App supplies transaction-bound
// stores, rolls back errors, and commits expected rejection results too (they
// may include failed-guess or consumption writes). Publish credentials and send
// pending delivery only after commit. Construct a service with NewService.
type Service struct {
	newID   func() string
	codeKey []byte
}

// NewService copies the shared secret used for code digests and supplies
// UUIDv4 IDs, following trainer.NewService. All replicas must use the same
// secret of at least 32 random bytes; startup owns loading that secret.
func NewService(codeKey []byte) (Service, error) {
	s := Service{newID: newUUID, codeKey: append([]byte(nil), codeKey...)}
	if err := s.validateKey(); err != nil {
		return Service{}, err
	}
	return s, nil
}

func newUUID() string {
	var id [16]byte
	rand.Read(id[:]) // Go 1.25 always fills the buffer or terminates the process.
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	h := hex.EncodeToString(id[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// Digest is storage material, never a credential or a public response.
type Digest [sha256.Size]byte

type Rejection string

const (
	RejectedVerification     Rejection = "verification_rejected"
	RejectedSession          Rejection = "session_rejected"
	RejectedCooldown         Rejection = "resend_cooldown"
	RejectedBudget           Rejection = "issuance_limit"
	RejectedOriginalMethod   Rejection = "use_original_method"
	RejectedIdentityConflict Rejection = "identity_conflict"
)

type Decision struct {
	Rejection Rejection // Empty means accepted; errors require rollback instead.
	RetryAt   time.Time // Populated for issuance limits.
}

func normalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || !strings.Contains(value, "@") {
		return "", fmt.Errorf("email: supply an email address without a display name: %w", ErrInvalid)
	}
	return value, nil
}

func digest(value string) Digest { return sha256.Sum256([]byte(value)) }

func (s Service) codeDigest(id, code string) Digest {
	mac := hmac.New(sha256.New, s.codeKey)
	// Length framing keeps the challenge ID and code unambiguous.
	_ = binary.Write(mac, binary.BigEndian, uint64(len(id)))
	_, _ = mac.Write([]byte(id))
	_, _ = mac.Write([]byte(code))
	var result Digest
	copy(result[:], mac.Sum(nil))
	return result
}

func (s Service) nextID() (string, error) {
	if s.newID == nil {
		return "", fmt.Errorf("service: construct with NewService: %w", ErrInvalid)
	}
	id := s.newID()
	if id == "" {
		return "", fmt.Errorf("generated ID: must be nonempty: %w", ErrInvalidState)
	}
	return id, nil
}

func (s Service) validateKey() error {
	if len(s.codeKey) < 32 {
		return fmt.Errorf("code key: configure at least 32 random bytes through NewService: %w", ErrInvalid)
	}
	return nil
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate email code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func newCredential() (string, error) {
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", fmt.Errorf("generate session credential: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(token[:]), nil
}
