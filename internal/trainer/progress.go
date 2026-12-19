package trainer

import (
	"context"
	"fmt"
	"slices"
)

type LatestResult string

const (
	ResultCorrect       LatestResult = "correct"
	ResultCorrectUnsure LatestResult = "correct_unsure"
	ResultWrongUnsure   LatestResult = "wrong_unsure"
	ResultWrong         LatestResult = "wrong"
	ResultUnanswered    LatestResult = "unanswered"
)

type Progress struct {
	Correct       int
	CorrectUnsure int
	WrongUnsure   int
	Wrong         int
	Unanswered    int
	Total         int
}

// QuestionResult deliberately contains neither the old answer nor the solution.
type QuestionResult struct {
	QuestionID   string
	Position     int
	LatestResult LatestResult
}

type ProgressView struct {
	Progress  Progress
	Questions []QuestionResult
}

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

type ProgressStore interface {
	ActiveCatalog(context.Context) (Catalog, error)
	// SubmittedAnswers returns submitted answers from this account's exams
	// (including active and imported exams) and practice in this bank. A nonempty
	// topicID limits the lookup to that entire topic; empty means the whole bank.
	// It may return only latest rows using submitted_at then ID, but must never
	// return drafts or unanswered slots.
	// One batched lookup supplies a whole topic/bank; no per-question queries.
	SubmittedAnswers(ctx context.Context, accountID, bankVersionID, topicID string) ([]Attempt, error)
}

// ProgressFor projects submitted history onto the supplied immutable catalog,
// which may be a topic or a whole bank. History MUST be scoped to one account
// by the caller, including its imported exams and practice attempts. Other
// question versions are ignored. The largest ID in lexicographic order breaks
// equal submission timestamps, independently of the history's input order.
// Questions retain catalog order; counts are question counts, not averages.
func ProgressFor(catalog []Question, history []Attempt) (ProgressView, error) {
	if err := validateCatalog(catalog); err != nil {
		return ProgressView{}, err
	}
	questions := make(map[string]Question, len(catalog))
	for _, q := range catalog {
		questions[q.ID] = q
	}
	latest := make(map[string]Attempt, len(catalog))
	for _, a := range history {
		q, relevant := questions[a.QuestionID]
		if !relevant {
			continue
		}
		if a.ID == "" || a.Feedback.SubmittedAt.IsZero() {
			return ProgressView{}, fmt.Errorf("history: supply only submitted attempts with IDs: %w", ErrInvalid)
		}
		feedback, err := evaluate(q, a.Feedback.AnswerPosition, a.Feedback.Unsure, a.Feedback.SubmittedAt)
		if err != nil {
			return ProgressView{}, err
		}
		if feedback.Correct != a.Feedback.Correct || feedback.CorrectAnswerPosition != a.Feedback.CorrectAnswerPosition {
			return ProgressView{}, fmt.Errorf("history: feedback must match the immutable question version: %w", ErrInvalid)
		}
		previous, ok := latest[a.QuestionID]
		if !ok || a.Feedback.SubmittedAt.After(previous.Feedback.SubmittedAt) ||
			(a.Feedback.SubmittedAt.Equal(previous.Feedback.SubmittedAt) && a.ID > previous.ID) {
			latest[a.QuestionID] = a
		}
	}
	view := ProgressView{Questions: make([]QuestionResult, 0, len(catalog))}
	view.Progress.Total = len(catalog)
	for _, q := range catalog {
		result := ResultUnanswered
		if a, ok := latest[q.ID]; ok {
			result = resultFor(a.Feedback)
		}
		view.Questions = append(view.Questions, QuestionResult{QuestionID: q.ID, Position: q.Position, LatestResult: result})
		switch result {
		case ResultCorrect:
			view.Progress.Correct++
		case ResultCorrectUnsure:
			view.Progress.CorrectUnsure++
		case ResultWrongUnsure:
			view.Progress.WrongUnsure++
		case ResultWrong:
			view.Progress.Wrong++
		case ResultUnanswered:
			view.Progress.Unanswered++
		}
	}
	return view, nil
}

// TopicProgress returns a compact manifest in published question order. Pass
// the active bank catalog; an empty topic has zero counts and an empty manifest.
func TopicProgress(topicID string, catalog []Question, history []Attempt) (ProgressView, error) {
	if topicID == "" {
		return ProgressView{}, fmt.Errorf("topic ID: must be supplied: %w", ErrInvalid)
	}
	if err := validateCatalog(catalog); err != nil {
		return ProgressView{}, err
	}
	var questions []Question
	for _, q := range catalog {
		if q.TopicID == topicID {
			questions = append(questions, q)
		}
	}
	slices.SortFunc(questions, func(a, b Question) int {
		if a.Position < b.Position {
			return -1
		}
		if a.Position > b.Position {
			return 1
		}
		return 0
	})
	return ProgressFor(questions, history)
}

// EntryQuestion selects the first never-answered question, falling back to
// the first question when all have results. Empty topics have no entry question.
func (v ProgressView) EntryQuestion() (questionID string, ok bool) {
	for _, q := range v.Questions {
		if q.LatestResult == ResultUnanswered {
			return q.QuestionID, true
		}
	}
	if len(v.Questions) == 0 {
		return "", false
	}
	return v.Questions[0].QuestionID, true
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

func resultFor(feedback Feedback) LatestResult {
	if feedback.Correct {
		if feedback.Unsure {
			return ResultCorrectUnsure
		}
		return ResultCorrect
	}
	if feedback.Unsure {
		return ResultWrongUnsure
	}
	return ResultWrong
}
