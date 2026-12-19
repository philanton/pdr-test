package trainer

// Service owns trainer use cases. Each store argument MUST be bound to the
// caller's transaction. The application begins/commits/rolls back that
// transaction, including rolling back on any error, and composes other domains
// there. Trainer never begins or commits transactions. Results become accepted
// responses only after the caller successfully commits.
//
// NewID and IntN are required only for starting a new exam. Startup supplies an
// ID generator and uniform randomness; tests supply deterministic functions.
type Service struct {
	NewID func() string
	IntN  func(int) int
}
