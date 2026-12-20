package httpapi

import (
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

// All wire values are explicit allowlists. Never marshal app/domain results,
// storage snapshots, credentials or pending deliveries directly.
type sessionDTO struct {
	Kind            app.SessionKind `json:"kind"`
	ActiveExamID    *string         `json:"active_exam_id"`
	LastEndedExamID *string         `json:"last_ended_exam_id"`
}

func session(view app.Session) sessionDTO {
	return sessionDTO{view.Kind, optionalString(view.ActiveExamID), optionalString(view.LastEndedExamID)}
}

type optionDTO struct {
	Position int    `json:"position"`
	Text     string `json:"text"`
}
type imageDTO struct {
	ID  string  `json:"id"`
	URL string  `json:"url"`
	Alt *string `json:"alt"`
}
type questionDTO struct {
	ID       string      `json:"id"`
	Position int         `json:"position"`
	Prompt   string      `json:"prompt"`
	Options  []optionDTO `json:"options"`
	Images   []imageDTO  `json:"images"`
}

func question(view trainer.QuestionView) questionDTO {
	result := questionDTO{ID: view.ID, Position: view.Position, Prompt: view.Content.Prompt, Options: []optionDTO{}, Images: []imageDTO{}}
	for _, option := range view.Content.Options {
		result.Options = append(result.Options, optionDTO{option.Position, option.Text})
	}
	for _, image := range view.Content.Images {
		result.Images = append(result.Images, imageDTO{ID: image.ID, URL: "/api/v1/images/" + image.ID, Alt: image.Alt})
	}
	return result
}

type feedbackDTO struct {
	AnswerPosition        int       `json:"answer_position"`
	CorrectAnswerPosition int       `json:"correct_answer_position"`
	Correct               bool      `json:"correct"`
	Unsure                bool      `json:"unsure"`
	SubmittedAt           time.Time `json:"submitted_at"`
}

func feedback(value trainer.Feedback) feedbackDTO {
	return feedbackDTO{value.AnswerPosition, value.CorrectAnswerPosition, value.Correct, value.Unsure, utc(value.SubmittedAt)}
}

type examSummaryDTO struct {
	ID             string            `json:"id"`
	State          trainer.ExamState `json:"state"`
	StartedAt      time.Time         `json:"started_at"`
	DeadlineAt     time.Time         `json:"deadline_at"`
	EndedAt        *time.Time        `json:"ended_at"`
	ServerTime     time.Time         `json:"server_time"`
	TotalQuestions int               `json:"total_questions"`
	AnsweredCount  int               `json:"answered_count"`
	CorrectCount   int               `json:"correct_count"`
	WrongCount     int               `json:"wrong_count"`
	Score          *int              `json:"score"`
	EndReason      *string           `json:"end_reason"`
}

func examSummary(view trainer.ExamSummary) examSummaryDTO {
	result := examSummaryDTO{ID: view.ID, State: view.State, StartedAt: utc(view.StartedAt), DeadlineAt: utc(view.DeadlineAt), ServerTime: utc(view.ServerTime),
		TotalQuestions: view.TotalQuestions, AnsweredCount: view.AnsweredCount, CorrectCount: view.CorrectCount, WrongCount: view.WrongCount, Score: view.Score, EndReason: optionalString(string(view.EndReason))}
	if view.EndedAt != nil {
		ended := utc(*view.EndedAt)
		result.EndedAt = &ended
	}
	return result
}

type slotDTO struct {
	AttemptID string       `json:"attempt_id"`
	Position  int          `json:"position"`
	Question  questionDTO  `json:"question"`
	Feedback  *feedbackDTO `json:"feedback"`
}
type examDTO struct {
	examSummaryDTO
	Slots []slotDTO `json:"slots"`
}

func exam(view trainer.ExamView) examDTO {
	result := examDTO{examSummaryDTO: examSummary(view.Summary), Slots: []slotDTO{}}
	for _, slot := range view.Slots {
		item := slotDTO{AttemptID: slot.AttemptID, Position: slot.Position, Question: question(slot.Question)}
		if slot.Feedback != nil {
			saved := feedback(*slot.Feedback)
			item.Feedback = &saved
		}
		result.Slots = append(result.Slots, item)
	}
	return result
}

type examAnswerDTO struct {
	Feedback feedbackDTO    `json:"feedback"`
	Exam     examSummaryDTO `json:"exam"`
}
type reviewItemDTO struct {
	Position int         `json:"position"`
	Question questionDTO `json:"question"`
	Feedback feedbackDTO `json:"feedback"`
}
type reviewDTO struct {
	ExamID string          `json:"exam_id"`
	Items  []reviewItemDTO `json:"items"`
}

func review(view trainer.ReviewView) reviewDTO {
	result := reviewDTO{ExamID: view.ExamID, Items: []reviewItemDTO{}}
	for _, item := range view.Items {
		result.Items = append(result.Items, reviewItemDTO{item.Position, question(item.Question), feedback(item.Feedback)})
	}
	return result
}

type progressDTO struct {
	Correct       int `json:"correct"`
	CorrectUnsure int `json:"correct_unsure"`
	WrongUnsure   int `json:"wrong_unsure"`
	Wrong         int `json:"wrong"`
	Unanswered    int `json:"unanswered"`
	Total         int `json:"total"`
}

func progress(value trainer.Progress) progressDTO {
	return progressDTO{value.Correct, value.CorrectUnsure, value.WrongUnsure, value.Wrong, value.Unanswered, value.Total}
}

type topicDTO struct {
	ID             string      `json:"id"`
	Title          string      `json:"title"`
	TopicNumber    int         `json:"topic_number"`
	SubtopicNumber *int        `json:"subtopic_number"`
	Progress       progressDTO `json:"progress"`
}
type topicsDTO struct {
	BankVersionID string      `json:"bank_version_id"`
	Progress      progressDTO `json:"progress"`
	Topics        []topicDTO  `json:"topics"`
}

func topics(view trainer.TopicsView) topicsDTO {
	result := topicsDTO{BankVersionID: view.BankVersionID, Progress: progress(view.Progress), Topics: []topicDTO{}}
	for _, topic := range view.Topics {
		result.Topics = append(result.Topics, topicDTO{topic.Topic.ID, topic.Topic.Title, topic.Topic.Number, topic.Topic.SubtopicNumber, progress(topic.Progress)})
	}
	return result
}

type questionResultDTO struct {
	ID           string               `json:"id"`
	Position     int                  `json:"position"`
	LatestResult trainer.LatestResult `json:"latest_result"`
}
type manifestDTO struct {
	TopicID   string              `json:"topic_id"`
	Progress  progressDTO         `json:"progress"`
	Questions []questionResultDTO `json:"questions"`
}

func manifest(view trainer.TopicQuestionsView) manifestDTO {
	result := manifestDTO{TopicID: view.TopicID, Progress: progress(view.Progress), Questions: []questionResultDTO{}}
	for _, q := range view.Questions {
		result.Questions = append(result.Questions, questionResultDTO{q.QuestionID, q.Position, q.LatestResult})
	}
	return result
}

type practiceQuestionDTO struct {
	Question     questionDTO          `json:"question"`
	LatestResult trainer.LatestResult `json:"latest_result"`
}
type practiceAnswerDTO struct {
	ID              string               `json:"id"`
	Feedback        feedbackDTO          `json:"feedback"`
	LatestResult    trainer.LatestResult `json:"latest_result"`
	TopicProgress   progressDTO          `json:"topic_progress"`
	OverallProgress progressDTO          `json:"overall_progress"`
}

func practiceAnswer(view trainer.PracticeAnswerResult) practiceAnswerDTO {
	return practiceAnswerDTO{view.ID, feedback(view.Feedback), view.LatestResult, progress(view.TopicProgress), progress(view.OverallProgress)}
}

type identityDTO struct {
	Provider     string  `json:"provider"`
	DisplayEmail *string `json:"display_email"`
}
type identitiesDTO struct {
	Identities []identityDTO `json:"identities"`
}

func identities(values []auth.IdentityView) identitiesDTO {
	result := identitiesDTO{Identities: []identityDTO{}}
	for _, value := range values {
		result.Identities = append(result.Identities, identityDTO{value.Provider, value.DisplayEmail})
	}
	return result
}
