package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/philanton/pdr-test/internal/app"
)

func (h *handler) getSession(c *gin.Context) {
	view, err := h.services.Sessions.GetSession(c.Request.Context(), credential(c.Request))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, session(view))
}
func (h *handler) startExam(c *gin.Context) {
	if !emptyBody(c) {
		return
	}
	view, err := h.services.Exams.StartExam(c.Request.Context(), credential(c.Request))
	if err != nil {
		h.fail(c, err)
		return
	}
	if view.Credential != "" {
		h.setCookie(c, sessionCookie, view.Credential, view.CredentialExpiresAt)
	}
	status := http.StatusOK
	if view.Created {
		status = http.StatusCreated
	}
	c.JSON(status, exam(view.Exam))
}
func (h *handler) getExam(c *gin.Context) {
	id, ok := pathID(c, "exam_id")
	if !ok {
		return
	}
	view, err := h.services.Exams.GetExam(c.Request.Context(), credential(c.Request), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, exam(view))
}

type answerRequest struct {
	AnswerPosition *int  `json:"answer_position"`
	Unsure         *bool `json:"unsure"`
}

func (h *handler) answerExam(c *gin.Context) {
	examID, ok := pathID(c, "exam_id")
	if !ok {
		return
	}
	attemptID, ok := pathID(c, "attempt_id")
	if !ok {
		return
	}
	var input answerRequest
	if !readJSON(c, &input) || !validAnswer(c, input.AnswerPosition, input.Unsure) {
		return
	}
	view, err := h.services.Exams.SubmitExamAnswer(c.Request.Context(), credential(c.Request), app.ExamAnswer{ExamID: examID, AttemptID: attemptID, AnswerPosition: *input.AnswerPosition, Unsure: *input.Unsure})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, examAnswerDTO{feedback(view.Feedback), examSummary(view.Exam)})
}
func (h *handler) abandonExam(c *gin.Context) {
	id, ok := pathID(c, "exam_id")
	if !ok || !emptyBody(c) {
		return
	}
	view, err := h.services.Exams.AbandonExam(c.Request.Context(), credential(c.Request), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, exam(view))
}
func (h *handler) reviewExam(c *gin.Context) {
	id, ok := pathID(c, "exam_id")
	if !ok {
		return
	}
	view, err := h.services.Exams.ReviewExam(c.Request.Context(), credential(c.Request), id)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, review(view))
}
func (h *handler) logout(c *gin.Context) {
	if !emptyBody(c) {
		return
	}
	if err := h.services.Sessions.Logout(c.Request.Context(), credential(c.Request)); err != nil {
		h.fail(c, err)
		return
	}
	clearCookie(c, sessionCookie)
	c.Status(http.StatusNoContent)
}
