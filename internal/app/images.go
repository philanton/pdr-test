package app

import (
	"context"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type objectReader interface {
	Get(context.Context, string) (Object, error)
}

// Images uses the same app-owned Store contract as the other use cases. Only
// object access is added; no second storage interface or transaction API exists.
type Images struct {
	store   Store
	auth    auth.Service
	trainer trainer.Service
	objects objectReader
}

func NewImages(store Store, authentication auth.Service, objects objectReader) *Images {
	return &Images{store: store, auth: authentication, trainer: trainer.NewService(), objects: objects}
}

func (s *Images) OpenImage(ctx context.Context, credential, id string) (Image, error) {
	var metadata trainer.ImageMetadata
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		resolved, err := s.auth.ResolveSession(ctx, tx, auth.SessionCommand{Credential: credential})
		if err != nil {
			return err
		}
		var owner trainer.Owner
		if resolved.Rejection == "" {
			if resolved.Session.AccountID != "" {
				owner.AccountID = resolved.Session.AccountID
			} else {
				owner.GuestSessionID = resolved.Session.ID
			}
		}
		metadata, err = s.trainer.Image(ctx, tx, owner, id)
		return err
	})
	if err != nil {
		return Image{}, err
	}
	object, err := s.objects.Get(ctx, metadata.StorageKey)
	if err != nil {
		return Image{}, err
	}
	return Image{Object: object, ContentType: metadata.ContentType}, nil
}
