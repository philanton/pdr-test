package trainer

import (
	"context"
	"fmt"
)

type GuestImportStore interface {
	ExamStatusStore
	// TransferEndedGuestExams changes only ownership of ALL ended exams for
	// this guest, preserving tickets, answers and results. Never transfer an
	// unfinished exam. The caller retains the guest ownership lock to commit.
	TransferEndedGuestExams(ctx context.Context, guestSessionID, accountID string) error
}

// FinishGuestSignIn rechecks the proven guest's effective active exam under the
// same owner lock as StartExam. A nonempty newAccountID authorizes importing ended
// exams only because app obtained AccountCreated from successful auth. Existing
// account sign-in passes an empty newAccountID and still checks the gate.
func (s Service) FinishGuestSignIn(ctx context.Context, store GuestImportStore, guestSessionID, newAccountID string) error {
	if guestSessionID == "" {
		return fmt.Errorf("guest import: supply the credential-proven guest session: %w", ErrInvalid)
	}
	status, err := s.ExamStatus(ctx, store, Owner{GuestSessionID: guestSessionID})
	if err != nil {
		return err
	}
	if status.ActiveExam != nil {
		return &ExamConflict{Exam: *status.ActiveExam, Cause: fmt.Errorf("finish the guest exam before signing in: %w", ErrConflict)}
	}
	if newAccountID != "" {
		if err := store.TransferEndedGuestExams(ctx, guestSessionID, newAccountID); err != nil {
			return fmt.Errorf("import ended guest exams: %w", err)
		}
	}
	return nil
}
