package trainer

// NewTestService supplies deterministic generators to external package tests.
func NewTestService(newID func() string, intN func(int) int) Service {
	return Service{newID: newID, intN: intN}
}
