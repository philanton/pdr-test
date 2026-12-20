package trainer

import "context"

type ImageMetadata struct {
	StorageKey  string
	ContentType string
	CurrentBank bool
}

type ImageStore interface {
	ImageMetadata(context.Context, string) (ImageMetadata, error)
	ExamHasImage(context.Context, Owner, string) (bool, error)
}

// Image permits current-bank catalog assets and historical assets pinned by an
// exam owned by this proven account/guest. No caller-selected key is accepted.
func (s Service) Image(ctx context.Context, store ImageStore, owner Owner, id string) (ImageMetadata, error) {
	metadata, err := store.ImageMetadata(ctx, id)
	if err != nil {
		return ImageMetadata{}, err
	}
	if !metadata.CurrentBank {
		if owner.AccountID == "" && owner.GuestSessionID == "" {
			return ImageMetadata{}, ErrNotFound
		}
		allowed, err := store.ExamHasImage(ctx, owner, id)
		if err != nil {
			return ImageMetadata{}, err
		}
		if !allowed {
			return ImageMetadata{}, ErrNotFound
		}
	}
	if metadata.StorageKey == "" || (metadata.ContentType != "image/png" && metadata.ContentType != "image/jpeg") {
		return ImageMetadata{}, ErrInvalidState
	}
	return metadata, nil
}
