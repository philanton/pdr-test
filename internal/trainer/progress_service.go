package trainer

import (
	"context"
	"fmt"
	"slices"
)

type TopicProgressView struct {
	Topic    Topic
	Progress Progress
}

type TopicsView struct {
	BankVersionID string
	Progress      Progress
	Topics        []TopicProgressView
}

type TopicQuestionsView struct {
	TopicID string
	ProgressView
}

type PracticeQuestionView struct {
	Question     QuestionView
	LatestResult LatestResult
}

func (s Service) Topics(ctx context.Context, store ProgressStore, accountID string) (TopicsView, error) {
	catalog, history, err := loadProgress(ctx, store, accountID, "")
	if err != nil {
		return TopicsView{}, err
	}
	questions := catalogRules(catalog)
	view, err := storedProgress(questions, history)
	if err != nil {
		return TopicsView{}, err
	}
	topics := append([]Topic(nil), catalog.Topics...)
	slices.SortFunc(topics, func(a, b Topic) int {
		if order := comparePosition(a.Number, b.Number); order != 0 {
			return order
		}
		aSub, bSub := 0, 0
		if a.SubtopicNumber != nil {
			aSub = *a.SubtopicNumber
		}
		if b.SubtopicNumber != nil {
			bSub = *b.SubtopicNumber
		}
		return comparePosition(aSub, bSub)
	})
	result := TopicsView{BankVersionID: catalog.BankVersionID, Progress: view.Progress, Topics: make([]TopicProgressView, 0, len(topics))}
	for _, topic := range topics {
		progress, err := TopicProgress(topic.ID, questions, history)
		if err != nil {
			return TopicsView{}, fmt.Errorf("topic history: %w: %v", ErrInvalidState, err)
		}
		if topic.SubtopicNumber != nil {
			sub := *topic.SubtopicNumber
			topic.SubtopicNumber = &sub
		}
		result.Topics = append(result.Topics, TopicProgressView{Topic: topic, Progress: progress.Progress})
	}
	return result, nil
}

func (s Service) TopicQuestions(ctx context.Context, store ProgressStore, accountID, topicID string) (TopicQuestionsView, error) {
	catalog, history, err := loadProgress(ctx, store, accountID, topicID)
	if err != nil {
		return TopicQuestionsView{}, err
	}
	if !hasTopic(catalog, topicID) {
		return TopicQuestionsView{}, ErrNotFound
	}
	view, err := TopicProgress(topicID, catalogRules(catalog), history)
	if err != nil {
		return TopicQuestionsView{}, fmt.Errorf("topic history: %w: %v", ErrInvalidState, err)
	}
	return TopicQuestionsView{TopicID: topicID, ProgressView: view}, nil
}

func (s Service) TopicQuestion(ctx context.Context, store ProgressStore, accountID, topicID, questionID string) (PracticeQuestionView, error) {
	catalog, history, err := loadProgress(ctx, store, accountID, topicID)
	if err != nil {
		return PracticeQuestionView{}, err
	}
	for _, q := range catalog.Questions {
		if q.Question.ID == questionID && q.Question.TopicID == topicID {
			view, err := storedProgress([]Question{q.Question}, history)
			if err != nil {
				return PracticeQuestionView{}, err
			}
			return PracticeQuestionView{Question: questionView(q), LatestResult: view.Questions[0].LatestResult}, nil
		}
	}
	return PracticeQuestionView{}, ErrNotFound
}

func loadProgress(ctx context.Context, store ProgressStore, accountID, topicID string) (Catalog, []Attempt, error) {
	if accountID == "" {
		return Catalog{}, nil, fmt.Errorf("account ID: must be supplied: %w", ErrInvalid)
	}
	catalog, err := store.ActiveCatalog(ctx)
	if err != nil {
		return Catalog{}, nil, fmt.Errorf("load active catalog: %w", err)
	}
	if err := validateCatalogData(catalog); err != nil {
		return Catalog{}, nil, err
	}
	if topicID != "" && !hasTopic(catalog, topicID) {
		return Catalog{}, nil, ErrNotFound
	}
	history, err := store.SubmittedAnswers(ctx, accountID, catalog.BankVersionID, topicID)
	if err != nil {
		return Catalog{}, nil, fmt.Errorf("load account progress: %w", err)
	}
	return catalog, history, nil
}

func storedProgress(questions []Question, history []Attempt) (ProgressView, error) {
	view, err := ProgressFor(questions, history)
	if err != nil {
		return ProgressView{}, fmt.Errorf("stored progress: %w: %v", ErrInvalidState, err)
	}
	return view, nil
}

func catalogRules(catalog Catalog) []Question {
	questions := make([]Question, len(catalog.Questions))
	for i, q := range catalog.Questions {
		questions[i] = q.Question
	}
	return questions
}

func hasTopic(catalog Catalog, id string) bool {
	for _, topic := range catalog.Topics {
		if topic.ID == id {
			return true
		}
	}
	return false
}
