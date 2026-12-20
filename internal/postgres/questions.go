package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/philanton/pdr-test/internal/trainer"
)

// Both pool and transaction reads use the same batched SQL. Transaction callers
// always pass their bound pgx.Tx; they never acquire another pool connection.
type questionReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *Store) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	return readQuestion(ctx, s.pool, id)
}
func (s *txStore) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	return readQuestion(ctx, s.tx, id)
}

func readQuestion(ctx context.Context, db questionReader, id string) (trainer.QuestionData, error) {
	questions, err := readQuestions(ctx, db, `q.id=$1::uuid`, id)
	if err != nil {
		return trainer.QuestionData{}, err
	}
	if len(questions) != 1 {
		return trainer.QuestionData{}, trainer.ErrNotFound
	}
	return questions[0], nil
}

func (s *txStore) ActiveCatalog(ctx context.Context) (trainer.Catalog, error) {
	var catalog trainer.Catalog
	err := s.tx.QueryRow(ctx, `SELECT id::text FROM question_bank_versions WHERE is_active`).Scan(&catalog.BankVersionID)
	if err != nil {
		return catalog, storageError(err)
	}
	rows, err := s.tx.Query(ctx, `SELECT id::text,topic_number,subtopic_number,title FROM question_topics WHERE bank_version_id=$1 ORDER BY topic_number,subtopic_number NULLS FIRST`, catalog.BankVersionID)
	if err != nil {
		return catalog, storageError(err)
	}
	for rows.Next() {
		var topic trainer.Topic
		if err := rows.Scan(&topic.ID, &topic.Number, &topic.SubtopicNumber, &topic.Title); err != nil {
			rows.Close()
			return catalog, err
		}
		catalog.Topics = append(catalog.Topics, topic)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return catalog, storageError(err)
	}
	catalog.Questions, err = readQuestions(ctx, s.tx, `t.bank_version_id=$1::uuid`, catalog.BankVersionID)
	return catalog, err
}

// Options/images use JSON aggregates only as row transport. They are decoded to
// domain values here; storage locations and solutions never enter safe views.
func readQuestions(ctx context.Context, db questionReader, predicate string, args ...any) ([]trainer.QuestionData, error) {
	rows, err := db.Query(ctx, `SELECT q.id::text,t.bank_version_id::text,q.topic_id::text,q.position,s.correct_answer_position,
        q.prompt,COALESCE(o.options,'[]'::jsonb),COALESCE(i.images,'[]'::jsonb)
        FROM questions q JOIN question_topics t ON t.id=q.topic_id JOIN question_solutions s ON s.question_id=q.id
        LEFT JOIN LATERAL (SELECT jsonb_agg(jsonb_build_object('Position',position,'Text',body) ORDER BY position) options
            FROM question_answer_options WHERE question_id=q.id) o ON true
        LEFT JOIN LATERAL (SELECT jsonb_agg(jsonb_build_object('ID',id::text,'Position',position,'Alt',alt_text) ORDER BY position) images
            FROM question_images WHERE question_id=q.id) i ON true
        WHERE `+predicate+` ORDER BY t.topic_number,t.subtopic_number NULLS FIRST,q.position`, args...)
	if err != nil {
		return nil, storageError(err)
	}
	defer rows.Close()
	result := []trainer.QuestionData{}
	for rows.Next() {
		var q trainer.QuestionData
		if err := rows.Scan(&q.Question.ID, &q.Question.BankVersionID, &q.Question.TopicID, &q.Question.Position, &q.Question.CorrectAnswerPosition,
			&q.Content.Prompt, &q.Content.Options, &q.Content.Images); err != nil {
			return nil, fmt.Errorf("read question content: %w", err)
		}
		q.Question.OptionCount = len(q.Content.Options)
		result = append(result, q)
	}
	return result, storageError(rows.Err())
}
