package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/philanton/pdr-test/internal/trainer"
)

func (h *handler) topics(c *gin.Context) {
	view, err := h.services.Practice.Topics(c.Request.Context(), credential(c.Request))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, topics(view))
}
func (h *handler) topicQuestions(c *gin.Context) {
	id, ok := pathID(c, "topic_id")
	if !ok {
		return
	}
	view, err := h.services.Practice.TopicQuestions(c.Request.Context(), credential(c.Request), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, manifest(view))
}
func (h *handler) topicQuestion(c *gin.Context) {
	topicID, ok := pathID(c, "topic_id")
	if !ok {
		return
	}
	questionID, ok := pathID(c, "question_id")
	if !ok {
		return
	}
	view, err := h.services.Practice.TopicQuestion(c.Request.Context(), credential(c.Request), topicID, questionID)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, practiceQuestionDTO{question(view.Question), view.LatestResult})
}

type practiceRequest struct {
	ID             string `json:"id"`
	QuestionID     string `json:"question_id"`
	AnswerPosition *int   `json:"answer_position"`
	Unsure         *bool  `json:"unsure"`
}

func (h *handler) answerPractice(c *gin.Context) {
	var input practiceRequest
	if !readJSON(c, &input) {
		return
	}
	id, err := uuid(input.ID)
	if err != nil {
		writeError(c, 400, "Check the submission ID.", map[string]string{"id": "Supply a new UUID for a new submission."})
		return
	}
	questionID, err := uuid(input.QuestionID)
	if err != nil {
		writeError(c, 400, "Check the question ID.", map[string]string{"question_id": "Supply the question UUID."})
		return
	}
	if !validAnswer(c, input.AnswerPosition, input.Unsure) {
		return
	}
	view, err := h.services.Practice.SubmitPracticeAnswer(c.Request.Context(), credential(c.Request), trainer.PracticeSubmission{ID: id, QuestionID: questionID, AnswerPosition: *input.AnswerPosition, Unsure: *input.Unsure})
	if err != nil {
		h.fail(c, err)
		return
	}
	status := http.StatusCreated
	if view.Replay {
		status = http.StatusOK
	}
	c.JSON(status, practiceAnswer(view))
}
