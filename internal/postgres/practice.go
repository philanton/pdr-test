package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/philanton/pdr-test/internal/trainer"
)

func attemptKey(id string) (string, error) {
	var parsed pgtype.UUID
	if err := parsed.Scan(id); err != nil {
		return "", fmt.Errorf("attempt ID: supply a UUID: %w", trainer.ErrInvalid)
	}
	return fmt.Sprintf("attempt:%x", parsed.Bytes), nil
}

func (s *txStore) LockPractice(ctx context.Context, accountID, id string) (*trainer.PracticeSnapshot, error) {
	key, err := attemptKey(id)
	if err != nil {
		return nil, err
	}
	if err := s.lockKey(ctx, key); err != nil {
		return nil, err
	}
	var saved trainer.PracticeSnapshot
	var examID *string
	var position *int
	var unsure *bool
	// A reserved exam slot must never appear as an unused practice ID, even
	// before its answer exists. Practice ownership comes only from learn_items.
	var answer trainer.Answer
	var at *time.Time
	err = s.tx.QueryRow(ctx, `SELECT a.id::text,COALESCE(l.account_id::text,''),a.question_id::text,a.exam_id::text,a.answer_position,a.unsure,a.submitted_at
        FROM question_answer_attempts a LEFT JOIN learn_items l ON l.attempt_id=a.id WHERE a.id=$1 FOR UPDATE OF a`, id).
		Scan(&saved.ID, &saved.AccountID, &saved.QuestionID, &examID, &position, &unsure, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err)
	}
	if examID != nil || saved.AccountID != accountID {
		return nil, trainer.ErrNotFound
	}
	if position == nil || unsure == nil || at == nil {
		return nil, trainer.ErrInvalidState
	}
	answer.AnswerPosition, answer.Unsure, answer.SubmittedAt = *position, *unsure, *at
	saved.Answer = answer
	return &saved, nil
}

func (s *txStore) InsertPractice(ctx context.Context, saved trainer.PracticeSnapshot) error {
	_, err := s.tx.Exec(ctx, `INSERT INTO question_answer_attempts (id,question_id,answer_position,unsure,submitted_at) VALUES ($1,$2,$3,$4,$5)`,
		saved.ID, saved.QuestionID, saved.Answer.AnswerPosition, saved.Answer.Unsure, saved.Answer.SubmittedAt)
	if err != nil {
		return storageError(err)
	}
	_, err = s.tx.Exec(ctx, `INSERT INTO learn_items (attempt_id,account_id) VALUES ($1,$2)`, saved.ID, saved.AccountID)
	return storageError(err)
}

func (s *txStore) SubmittedAnswers(ctx context.Context, accountID, bankVersionID, topicID string) ([]trainer.Attempt, error) {
	// One batched query, scoped to account ownership on both paths. UUID byte
	// ordering agrees with lexicographic order of canonical UUID strings.
	rows, err := s.tx.Query(ctx, `SELECT DISTINCT ON (a.question_id) a.id::text,a.question_id::text,a.answer_position,s.correct_answer_position,a.unsure,a.submitted_at
        FROM question_answer_attempts a JOIN questions q ON q.id=a.question_id
        JOIN question_topics t ON t.id=q.topic_id JOIN question_solutions s ON s.question_id=q.id
        LEFT JOIN exams e ON e.id=a.exam_id LEFT JOIN learn_items l ON l.attempt_id=a.id
        WHERE a.submitted_at IS NOT NULL AND t.bank_version_id=$2 AND ($3::uuid IS NULL OR t.id=$3::uuid)
          AND (e.account_id=$1 OR l.account_id=$1)
        ORDER BY a.question_id,a.submitted_at DESC,a.id DESC`, accountID, bankVersionID, optionalID(topicID))
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	var result []trainer.Attempt
	for rows.Next() {
		var attempt trainer.Attempt
		f := &attempt.Feedback
		if err := rows.Scan(&attempt.ID, &attempt.QuestionID, &f.AnswerPosition, &f.CorrectAnswerPosition, &f.Unsure, &f.SubmittedAt); err != nil {
			return nil, err
		}
		f.Correct = f.AnswerPosition == f.CorrectAnswerPosition
		result = append(result, attempt)
	}
	return result, storageError(rows.Err())
}
