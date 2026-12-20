package trainer

import (
	"crypto/rand"
	"encoding/hex"
	random "math/rand/v2"
)

// Service owns trainer use cases. Stores for locking or multi-query operations
// MUST be bound to the caller's transaction; the immutable Question read can use
// a pool-backed store. The application's storage begins/commits/rolls back that
// transaction, including rolling back on any error, and composes other domains
// there. Trainer never begins or commits transactions. Results become accepted
// responses only after the caller successfully commits.
//
// Construct a service with NewService.
type Service struct {
	newID func() string
	intN  func(int) int
}

// NewService returns a trainer service with default ID generation and question selection.
func NewService() Service {
	return Service{newID: newUUID, intN: random.IntN}
}

// newUUID returns an RFC 9562 version 4 UUID for the exam and attempt rows.
func newUUID() string {
	var id [16]byte
	rand.Read(id[:]) // Go 1.25 always fills the buffer or terminates the process.
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	h := hex.EncodeToString(id[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
