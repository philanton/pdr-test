package httpapi

import (
	"net/http"

	"github.com/philanton/pdr-test/internal/app"
)

func (h *handler) getSession(w http.ResponseWriter, r *http.Request) {
	view, err := h.services.Sessions.GetSession(r.Context(), credential(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, session(view))
}
func (h *handler) startExam(w http.ResponseWriter, r *http.Request) {
	if !emptyBody(w, r) {
		return
	}
	view, err := h.services.Exams.StartExam(r.Context(), credential(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if view.Credential != "" {
		h.setCookie(w, sessionCookie, view.Credential, view.CredentialExpiresAt)
	}
	status := http.StatusOK
	if view.Created {
		status = http.StatusCreated
	}
	writeJSON(w, status, exam(view.Exam))
}
func (h *handler) getExam(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "exam_id")
	if !ok {
		return
	}
	view, err := h.services.Exams.GetExam(r.Context(), credential(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, exam(view))
}

type answerRequest struct {
	AnswerPosition *int  `json:"answer_position"`
	Unsure         *bool `json:"unsure"`
}

func (h *handler) answerExam(w http.ResponseWriter, r *http.Request) {
	examID, ok := pathID(w, r, "exam_id")
	if !ok {
		return
	}
	attemptID, ok := pathID(w, r, "attempt_id")
	if !ok {
		return
	}
	var input answerRequest
	if !readJSON(w, r, &input) || !validAnswer(w, input.AnswerPosition, input.Unsure) {
		return
	}
	view, err := h.services.Exams.SubmitExamAnswer(r.Context(), credential(r), app.ExamAnswer{ExamID: examID, AttemptID: attemptID, AnswerPosition: *input.AnswerPosition, Unsure: *input.Unsure})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, examAnswerDTO{feedback(view.Feedback), examSummary(view.Exam)})
}
func (h *handler) abandonExam(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "exam_id")
	if !ok || !emptyBody(w, r) {
		return
	}
	view, err := h.services.Exams.AbandonExam(r.Context(), credential(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, exam(view))
}
func (h *handler) reviewExam(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "exam_id")
	if !ok {
		return
	}
	view, err := h.services.Exams.ReviewExam(r.Context(), credential(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, review(view))
}
func (h *handler) logout(w http.ResponseWriter, r *http.Request) {
	if !emptyBody(w, r) {
		return
	}
	if err := h.services.Sessions.Logout(r.Context(), credential(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	clearCookie(w, sessionCookie)
	w.WriteHeader(http.StatusNoContent)
}
