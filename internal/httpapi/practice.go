package httpapi

import (
	"net/http"

	"github.com/philanton/pdr-test/internal/trainer"
)

func (h *handler) topics(w http.ResponseWriter, r *http.Request) {
	view, err := h.services.Practice.Topics(r.Context(), credential(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, topics(view))
}
func (h *handler) topicQuestions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "topic_id")
	if !ok {
		return
	}
	view, err := h.services.Practice.TopicQuestions(r.Context(), credential(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, manifest(view))
}
func (h *handler) topicQuestion(w http.ResponseWriter, r *http.Request) {
	topicID, ok := pathID(w, r, "topic_id")
	if !ok {
		return
	}
	questionID, ok := pathID(w, r, "question_id")
	if !ok {
		return
	}
	view, err := h.services.Practice.TopicQuestion(r.Context(), credential(r), topicID, questionID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, practiceQuestionDTO{question(view.Question), view.LatestResult})
}

type practiceRequest struct {
	ID             string `json:"id"`
	QuestionID     string `json:"question_id"`
	AnswerPosition *int   `json:"answer_position"`
	Unsure         *bool  `json:"unsure"`
}

func (h *handler) answerPractice(w http.ResponseWriter, r *http.Request) {
	var input practiceRequest
	if !readJSON(w, r, &input) {
		return
	}
	id, err := uuid(input.ID)
	if err != nil {
		writeError(w, 400, "Перевірте ідентифікатор відповіді.", map[string]string{"id": "Потрібен новий UUID для нової відповіді."})
		return
	}
	questionID, err := uuid(input.QuestionID)
	if err != nil {
		writeError(w, 400, "Перевірте ідентифікатор запитання.", map[string]string{"question_id": "Потрібен UUID запитання."})
		return
	}
	if !validAnswer(w, input.AnswerPosition, input.Unsure) {
		return
	}
	view, err := h.services.Practice.SubmitPracticeAnswer(r.Context(), credential(r), trainer.PracticeSubmission{ID: id, QuestionID: questionID, AnswerPosition: *input.AnswerPosition, Unsure: *input.Unsure})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if view.Replay {
		status = http.StatusOK
	}
	writeJSON(w, status, practiceAnswer(view))
}
