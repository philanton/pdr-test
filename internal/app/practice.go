package app

import (
	"context"

	"github.com/philanton/pdr-test/internal/trainer"
)

func (s *Service) Topics(ctx context.Context, credential string) (trainer.TopicsView, error) {
	var result trainer.TopicsView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, true)
		if err != nil {
			return err
		}
		result, err = s.trainer.Topics(ctx, tx, owner.AccountID)
		return err
	})
	if err != nil {
		return trainer.TopicsView{}, err
	}
	return result, nil
}

func (s *Service) TopicQuestions(ctx context.Context, credential, topicID string) (trainer.TopicQuestionsView, error) {
	var result trainer.TopicQuestionsView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, true)
		if err != nil {
			return err
		}
		result, err = s.trainer.TopicQuestions(ctx, tx, owner.AccountID, topicID)
		return err
	})
	if err != nil {
		return trainer.TopicQuestionsView{}, err
	}
	return result, nil
}

func (s *Service) TopicQuestion(ctx context.Context, credential, topicID, questionID string) (trainer.PracticeQuestionView, error) {
	var result trainer.PracticeQuestionView
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, true)
		if err != nil {
			return err
		}
		result, err = s.trainer.TopicQuestion(ctx, tx, owner.AccountID, topicID, questionID)
		return err
	})
	if err != nil {
		return trainer.PracticeQuestionView{}, err
	}
	return result, nil
}

func (s *Service) SubmitPracticeAnswer(ctx context.Context, credential string, submission trainer.PracticeSubmission) (trainer.PracticeAnswerResult, error) {
	var result trainer.PracticeAnswerResult
	err := s.store.WithinTx(ctx, func(tx TxStore) error {
		owner, err := s.owner(ctx, tx, credential, true)
		if err != nil {
			return err
		}
		result, err = s.trainer.SubmitPracticeAnswer(ctx, tx, trainer.SubmitPracticeAnswerCommand{AccountID: owner.AccountID, PracticeSubmission: submission})
		return err
	})
	if err != nil {
		return trainer.PracticeAnswerResult{}, err
	}
	return result, nil
}
