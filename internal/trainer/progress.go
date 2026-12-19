package trainer

import (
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
