package trainer

import (
	"fmt"
	"slices"
	"time"
)

// restoreExam validates the storage boundary before directly restoring an
// aggregate. It never re-submits answers or guesses historical event ordering.
func restoreExam(snapshot ExamSnapshot) (exam Exam, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("restore exam %s: %w: %v", snapshot.ID, ErrInvalidState, err)
		}
	}()
	if err := snapshot.Owner.validate(); err != nil {
		return Exam{}, err
	}
	if snapshot.BankVersionID == "" || len(snapshot.Slots) != ExamQuestionCount {
		return Exam{}, fmt.Errorf("supply pinned bank and 20 slots")
	}
	slots := orderedSlots(snapshot.Slots)
	ticket := make([]ExamQuestion, len(slots))
	for i, slot := range slots {
		if slot.Position != i+1 || slot.Question.Question.BankVersionID != snapshot.BankVersionID {
			return Exam{}, fmt.Errorf("slots must have positions 1–20 in the pinned bank")
		}
		if err := validateQuestionData(slot.Question); err != nil {
			return Exam{}, err
		}
		ticket[i] = ExamQuestion{AttemptID: slot.AttemptID, Question: slot.Question.Question}
	}
	exam, err = NewExam(snapshot.ID, ticket, snapshot.StartedAt)
	if err != nil {
		return Exam{}, err
	}
	var latest, latestWrong time.Time
	correct, wrong := 0, 0
	for _, slot := range slots {
		if slot.Answer == nil {
			continue
		}
		a := *slot.Answer
		if a.SubmittedAt.Before(snapshot.StartedAt) || !a.SubmittedAt.Before(snapshot.StartedAt.Add(ExamDuration)) {
			return Exam{}, fmt.Errorf("answer time must be within the exam's open interval")
		}
		feedback, err := evaluate(slot.Question.Question, a.AnswerPosition, a.Unsure, a.SubmittedAt)
		if err != nil {
			return Exam{}, err
		}
		exam.attempts[slot.AttemptID] = Attempt{ID: slot.AttemptID, QuestionID: slot.Question.Question.ID, Feedback: feedback}
		if feedback.Correct {
			correct++
		} else {
			wrong++
			if a.SubmittedAt.After(latestWrong) {
				latestWrong = a.SubmittedAt
			}
		}
		if a.SubmittedAt.After(latest) {
			latest = a.SubmittedAt
		}
	}
	terminalAnswers := wrong >= 3 || len(exam.attempts) == ExamQuestionCount
	if wrong > 3 {
		return Exam{}, fmt.Errorf("answers cannot continue after the third mistake")
	}
	if wrong == 3 && latest.After(latestWrong) {
		return Exam{}, fmt.Errorf("a submission follows the terminal third mistake")
	}
	if snapshot.End == nil {
		if terminalAnswers {
			return Exam{}, fmt.Errorf("terminal answers must have an atomic saved result")
		}
		return exam, nil
	}
	end := *snapshot.End
	deadline := snapshot.StartedAt.Add(ExamDuration)
	if end.EndedAt.IsZero() || end.EndedAt.Before(snapshot.StartedAt) || end.EndedAt.Before(latest) || end.EndedAt.After(deadline) || end.Score != correct {
		return Exam{}, fmt.Errorf("terminal time and score must match the submitted answers and deadline")
	}
	if end.Abandoned {
		if terminalAnswers || !end.EndedAt.Before(deadline) {
			return Exam{}, fmt.Errorf("abandonment must precede any other terminal condition")
		}
	} else if terminalAnswers {
		if !end.EndedAt.Equal(latest) {
			return Exam{}, fmt.Errorf("terminal answer time must equal exam end time")
		}
	} else if !end.EndedAt.Equal(deadline) {
		return Exam{}, fmt.Errorf("an incomplete non-abandoned exam must end at its deadline")
	}
	exam.endedAt, exam.abandoned = end.EndedAt, end.Abandoned
	return exam, nil
}

func orderedSlots(slots []ExamSlotSnapshot) []ExamSlotSnapshot {
	ordered := append([]ExamSlotSnapshot(nil), slots...)
	slices.SortFunc(ordered, func(a, b ExamSlotSnapshot) int { return comparePosition(a.Position, b.Position) })
	return ordered
}

func comparePosition(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func validateQuestionData(q QuestionData) error {
	if err := q.Question.validate(); err != nil {
		return err
	}
	if q.Content.Prompt == "" || len(q.Content.Options) != q.Question.OptionCount {
		return fmt.Errorf("question %s: supply prompt and all ordered options", q.Question.ID)
	}
	for i, option := range q.Content.Options {
		if option.Position != i+1 || option.Text == "" {
			return fmt.Errorf("question %s: options need consecutive positions and text", q.Question.ID)
		}
	}
	for i, image := range q.Content.Images {
		if image.ID == "" || image.Position != i+1 {
			return fmt.Errorf("question %s: images need IDs and consecutive positions", q.Question.ID)
		}
	}
	return nil
}

func validateCatalogData(c Catalog) error {
	if c.BankVersionID == "" {
		return fmt.Errorf("catalog: missing bank version: %w", ErrInvalidState)
	}
	topics := make(map[string]bool, len(c.Topics))
	for _, topic := range c.Topics {
		if topic.ID == "" || topics[topic.ID] || topic.Number < 1 || (topic.SubtopicNumber != nil && *topic.SubtopicNumber < 1) {
			return fmt.Errorf("catalog: invalid topic identity/order: %w", ErrInvalidState)
		}
		topics[topic.ID] = true
	}
	questions := make([]Question, len(c.Questions))
	positions := make(map[string]map[int]bool)
	for i, q := range c.Questions {
		if err := validateQuestionData(q); err != nil {
			return fmt.Errorf("catalog: %w: %v", ErrInvalidState, err)
		}
		if q.Question.BankVersionID != c.BankVersionID || !topics[q.Question.TopicID] {
			return fmt.Errorf("catalog: question outside bank/topic: %w", ErrInvalidState)
		}
		if positions[q.Question.TopicID] == nil {
			positions[q.Question.TopicID] = make(map[int]bool)
		}
		if positions[q.Question.TopicID][q.Question.Position] {
			return fmt.Errorf("catalog: duplicate question position: %w", ErrInvalidState)
		}
		positions[q.Question.TopicID][q.Question.Position] = true
		questions[i] = q.Question
	}
	if err := validateCatalog(questions); err != nil {
		return fmt.Errorf("catalog: %w: %v", ErrInvalidState, err)
	}
	return nil
}
