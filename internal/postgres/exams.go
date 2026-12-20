package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/philanton/pdr-test/internal/trainer"
)

const examColumns = `id::text,COALESCE(account_id::text,''),COALESCE(guest_session_id::text,''),bank_version_id::text,started_at,ended_at,score,abandoned`
const ownedExam = `((account_id=$1::uuid AND $2::uuid IS NULL) OR (guest_session_id=$2::uuid AND $1::uuid IS NULL))`

func (s *txStore) LockOwner(ctx context.Context, owner trainer.Owner) error {
	if owner.AccountID != "" {
		return s.LockAccount(ctx, owner.AccountID)
	}
	var id string
	// This is the same row LockSession holds; rotation retains it, including
	// after revoked_at is set in this transaction. Do not filter revocation.
	return storageError(s.tx.QueryRow(ctx, `SELECT id::text FROM sessions WHERE id=$1 AND account_id IS NULL FOR UPDATE`, owner.GuestSessionID).Scan(&id))
}

func (s *txStore) LockExam(ctx context.Context, owner trainer.Owner, id string) (trainer.ExamSnapshot, error) {
	row := s.tx.QueryRow(ctx, `SELECT `+examColumns+` FROM exams WHERE id=$3 AND `+ownedExam+` FOR UPDATE`, optionalID(owner.AccountID), optionalID(owner.GuestSessionID), id)
	return s.examSnapshot(ctx, row)
}

func (s *txStore) LockActiveExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	row := s.tx.QueryRow(ctx, `SELECT `+examColumns+` FROM exams WHERE ended_at IS NULL AND `+ownedExam+` FOR UPDATE`, optionalID(owner.AccountID), optionalID(owner.GuestSessionID))
	return s.examSnapshot(ctx, row)
}

func (s *txStore) LockLatestEndedExam(ctx context.Context, owner trainer.Owner) (trainer.ExamSnapshot, error) {
	row := s.tx.QueryRow(ctx, `SELECT `+examColumns+` FROM exams WHERE ended_at IS NOT NULL AND `+ownedExam+` ORDER BY ended_at DESC,id DESC LIMIT 1 FOR UPDATE`, optionalID(owner.AccountID), optionalID(owner.GuestSessionID))
	return s.examSnapshot(ctx, row)
}

func scanExam(row pgx.Row) (trainer.ExamSnapshot, error) {
	var exam trainer.ExamSnapshot
	var ended *time.Time
	var score *int
	var abandoned bool
	err := row.Scan(&exam.ID, &exam.Owner.AccountID, &exam.Owner.GuestSessionID, &exam.BankVersionID, &exam.StartedAt, &ended, &score, &abandoned)
	if err != nil {
		return exam, storageError(err)
	}
	if (ended == nil) != (score == nil) {
		return exam, fmt.Errorf("partial exam end: %w", trainer.ErrInvalidState)
	}
	if ended != nil {
		exam.End = &trainer.ExamEnd{EndedAt: *ended, Score: *score, Abandoned: abandoned}
	}
	return exam, nil
}

func (s *txStore) examSnapshot(ctx context.Context, row pgx.Row) (trainer.ExamSnapshot, error) {
	exam, err := scanExam(row)
	if err != nil {
		return exam, err
	}
	return s.examSlots(ctx, exam)
}

func (s *txStore) examSlots(ctx context.Context, exam trainer.ExamSnapshot) (trainer.ExamSnapshot, error) {
	questions, err := readQuestions(ctx, s.tx, `q.id IN (SELECT question_id FROM question_answer_attempts WHERE exam_id=$1::uuid)`, exam.ID)
	if err != nil {
		return exam, err
	}
	byID := make(map[string]trainer.QuestionData, len(questions))
	for _, q := range questions {
		byID[q.Question.ID] = q
	}
	rows, err := s.tx.Query(ctx, `SELECT id::text,exam_position,question_id::text,answer_position,unsure,submitted_at FROM question_answer_attempts WHERE exam_id=$1 ORDER BY exam_position`, exam.ID)
	if err != nil {
		return exam, storageError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var slot trainer.ExamSlotSnapshot
		var questionID string
		var position *int
		var unsure *bool
		var submitted *time.Time
		if err := rows.Scan(&slot.AttemptID, &slot.Position, &questionID, &position, &unsure, &submitted); err != nil {
			return exam, err
		}
		if (position == nil) != (unsure == nil) || (position == nil) != (submitted == nil) {
			return exam, fmt.Errorf("partial answer: %w", trainer.ErrInvalidState)
		}
		if position != nil {
			slot.Answer = &trainer.Answer{AnswerPosition: *position, Unsure: *unsure, SubmittedAt: *submitted}
		}
		var ok bool
		slot.Question, ok = byID[questionID]
		if !ok {
			return exam, fmt.Errorf("missing slot question: %w", trainer.ErrInvalidState)
		}
		exam.Slots = append(exam.Slots, slot)
	}
	return exam, storageError(rows.Err())
}

func (s *txStore) InsertExam(ctx context.Context, exam trainer.ExamSnapshot) error {
	// Exam slots and practice share the global attempt-ID namespace. Reserve
	// all new keys in order, including before their rows exist, so a guessed
	// slot ID cannot race practice insertion into a different ownership path.
	keys := make([]string, 0, len(exam.Slots))
	for _, slot := range exam.Slots {
		key, err := attemptKey(slot.AttemptID)
		if err != nil {
			return err
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if err := s.lockKey(ctx, key); err != nil {
			return err
		}
	}
	_, err := s.tx.Exec(ctx, `INSERT INTO exams (id,account_id,guest_session_id,bank_version_id,started_at) VALUES ($1,$2,$3,$4,$5)`,
		exam.ID, optionalID(exam.Owner.AccountID), optionalID(exam.Owner.GuestSessionID), exam.BankVersionID, exam.StartedAt)
	if err != nil {
		return storageError(err)
	}
	for _, slot := range exam.Slots {
		_, err := s.tx.Exec(ctx, `INSERT INTO question_answer_attempts (id,question_id,exam_id,exam_position) VALUES ($1,$2,$3,$4)`, slot.AttemptID, slot.Question.Question.ID, exam.ID, slot.Position)
		if err != nil {
			return storageError(err)
		}
	}
	return nil
}

func (s *txStore) SaveExam(ctx context.Context, id string, change trainer.ExamChange) error {
	if change.Answer != nil {
		a := change.Answer
		tag, err := s.tx.Exec(ctx, `UPDATE question_answer_attempts SET answer_position=$3,unsure=$4,submitted_at=$5
            WHERE exam_id=$1 AND id=$2 AND submitted_at IS NULL`, id, a.AttemptID, a.Answer.AnswerPosition, a.Answer.Unsure, a.Answer.SubmittedAt)
		if err := requireRow(tag, err); err != nil {
			return err
		}
	}
	if change.End != nil {
		e := change.End
		tag, err := s.tx.Exec(ctx, `UPDATE exams SET ended_at=$2,score=$3,abandoned=$4 WHERE id=$1 AND ended_at IS NULL`, id, e.EndedAt, e.Score, e.Abandoned)
		if err := requireRow(tag, err); err != nil {
			return err
		}
	}
	return nil
}

func (s *txStore) TransferEndedGuestExams(ctx context.Context, guestSessionID, accountID string) error {
	_, err := s.tx.Exec(ctx, `UPDATE exams SET account_id=$2,guest_session_id=NULL WHERE guest_session_id=$1 AND ended_at IS NOT NULL`, guestSessionID, accountID)
	return storageError(err)
}

func (s *txStore) LockDueExams(ctx context.Context, limit int) ([]trainer.ExamSnapshot, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("expiry limit must be positive: %w", trainer.ErrInvalid)
	}
	rows, err := s.tx.Query(ctx, `SELECT `+examColumns+` FROM exams WHERE ended_at IS NULL AND started_at <= clock_timestamp()-$2::interval
        ORDER BY started_at,id LIMIT $1 FOR UPDATE SKIP LOCKED`, limit, pgtype.Interval{Microseconds: trainer.ExamDuration.Microseconds(), Valid: true})
	if err != nil {
		return nil, storageError(err)
	}
	var exams []trainer.ExamSnapshot
	for rows.Next() {
		exam, err := scanExam(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		exams = append(exams, exam)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageError(err)
	}
	for i := range exams {
		exams[i], err = s.examSlots(ctx, exams[i])
		if err != nil {
			return nil, err
		}
	}
	return exams, nil
}
