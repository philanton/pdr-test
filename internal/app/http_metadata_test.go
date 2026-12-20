package app_test

import (
	"testing"
)

func TestCredentialExpiryMetadataMatchesPersistedSessionAndIsWithheldOnFailure(t *testing.T) {
	s, d, m, ctx := fixture(t)
	guest := startExam(t, s, ctx, "")
	if guest.CredentialExpiresAt != storedSession(d, guest.Credential).ExpiresAt {
		t.Fatal("guest cookie expiry differs from the saved session")
	}
	resumed := startExam(t, s, ctx, guest.Credential)
	if resumed.Credential != "" || !resumed.CredentialExpiresAt.IsZero() {
		t.Fatal("resume returned new credential metadata")
	}
	cmd := issue(t, s, m, ctx, "")
	d.commitFailure = true
	failed, err := s.CompleteEmailSignIn(ctx, cmd)
	if err == nil || failed.Credential != "" || !failed.CredentialExpiresAt.IsZero() {
		t.Fatal("failed commit exposed account credential metadata")
	}
	d.commitFailure = false
	result, err := s.CompleteEmailSignIn(ctx, cmd)
	if err != nil || result.CredentialExpiresAt != storedSession(d, result.Credential).ExpiresAt {
		t.Fatal("account cookie expiry differs from the saved session")
	}
}
