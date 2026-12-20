package auth

import (
	"context"
	"fmt"
)

// IdentityView contains only the fields needed by Account, never subjects or
// credential material. Google authentication remains outside the local v1 scope.
type IdentityView struct {
	Provider     string
	DisplayEmail *string
}

type IdentityStore interface {
	AccountIdentities(context.Context, string) ([]IdentityView, error)
}

func (s Service) Identities(ctx context.Context, store IdentityStore, accountID string) ([]IdentityView, error) {
	if accountID == "" {
		return nil, fmt.Errorf("identities: supply a proven account ID: %w", ErrInvalid)
	}
	identities, err := store.AccountIdentities(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("read account identities: %w", err)
	}
	if identities == nil {
		identities = []IdentityView{}
	}
	return identities, nil
}
