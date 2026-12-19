package trainer_test

import (
	"context"
	"fmt"

	"github.com/philanton/pdr-test/internal/trainer"
)

func catalog(n int) []trainer.Question {
	questions := make([]trainer.Question, n)
	for i := range questions {
		questions[i] = trainer.Question{ID: fmt.Sprintf("q-%03d", i), BankVersionID: "bank-1",
			TopicID: "topic-1", Position: i + 1, OptionCount: 3, CorrectAnswerPosition: 2}
	}
	return questions
}

func dataCatalog(n int) trainer.Catalog {
	c := trainer.Catalog{BankVersionID: "bank-1", Topics: []trainer.Topic{{ID: "topic-1", Number: 1, Title: "Synthetic topic"}}}
	for _, q := range catalog(n) {
		c.Questions = append(c.Questions, trainer.QuestionData{Question: q, Content: trainer.QuestionContent{Prompt: "Synthetic question", Options: []trainer.AnswerOption{
			{Position: 1, Text: "First"}, {Position: 2, Text: "Second"}, {Position: 3, Text: "Third"},
		}}})
	}
	return c
}

func (m *memoryStore) ActiveCatalog(ctx context.Context) (trainer.Catalog, error) {
	if err := m.call(ctx, "catalog"); err != nil {
		return trainer.Catalog{}, err
	}
	return m.catalog, nil
}

func (m *memoryStore) QuestionVersion(ctx context.Context, id string) (trainer.QuestionData, error) {
	if err := m.call(ctx, "question-version"); err != nil {
		return trainer.QuestionData{}, err
	}
	for _, q := range m.catalog.Questions {
		if q.Question.ID == id {
			return q, nil
		}
	}
	return trainer.QuestionData{}, trainer.ErrNotFound
}
