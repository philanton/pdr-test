package postgres

import (
	"context"
	"github.com/philanton/pdr-test/internal/trainer"
)

func (s *txStore) ImageMetadata(ctx context.Context, id string) (trainer.ImageMetadata, error) {
	var image trainer.ImageMetadata
	err := s.tx.QueryRow(ctx, `SELECT i.storage_key,i.content_type,b.is_active FROM question_images i
        JOIN questions q ON q.id=i.question_id JOIN question_topics t ON t.id=q.topic_id
        JOIN question_bank_versions b ON b.id=t.bank_version_id WHERE i.id=$1`, id).Scan(&image.StorageKey, &image.ContentType, &image.CurrentBank)
	return image, storageError(err)
}

func (s *txStore) ExamHasImage(ctx context.Context, owner trainer.Owner, id string) (bool, error) {
	var allowed bool
	err := s.tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM question_images i
        JOIN question_answer_attempts a ON a.question_id=i.question_id JOIN exams e ON e.id=a.exam_id
        WHERE i.id=$1 AND ((e.account_id=$2::uuid AND $3::uuid IS NULL) OR (e.guest_session_id=$3::uuid AND $2::uuid IS NULL)))`,
		id, optionalID(owner.AccountID), optionalID(owner.GuestSessionID)).Scan(&allowed)
	return allowed, storageError(err)
}
