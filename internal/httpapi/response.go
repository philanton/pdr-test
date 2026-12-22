package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type errorDTO struct {
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	Exam    *examSummaryDTO   `json:"exam,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, status int, message string, fields map[string]string) {
	writeJSON(w, status, errorDTO{Message: message, Fields: fields})
}

func (h *handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var conflict *trainer.ExamConflict
	switch {
	case errors.As(err, &conflict):
		summary := examSummary(conflict.Exam)
		writeJSON(w, 409, errorDTO{Message: "Exam state changed. Refresh the result.", Exam: &summary})
	case errors.Is(err, app.ErrUnauthenticated):
		writeError(w, 401, "An account session is required.", nil)
	case errors.Is(err, trainer.ErrNotFound), errors.Is(err, app.ErrObjectNotFound):
		writeError(w, 404, "Not found.", nil)
	case errors.Is(err, app.ErrActiveGuestExam):
		writeError(w, 409, "Finish the guest exam before signing in.", nil)
	case errors.Is(err, trainer.ErrConflict):
		writeError(w, 409, "A saved answer or terminal state cannot be changed.", nil)
	case errors.Is(err, trainer.ErrInvalid), errors.Is(err, auth.ErrInvalid):
		writeError(w, 400, "Check the input and select an available answer option.", nil)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(w, 503, "Service temporarily unavailable. Try again.", nil)
	default:
		status := http.StatusInternalServerError
		var temporary interface{ Temporary() bool }
		if errors.As(err, &temporary) && temporary.Temporary() {
			status = http.StatusServiceUnavailable
		}
		h.services.ReportError(r.Context(), err)
		writeError(w, status, "Request failed. Please try again.", nil)
	}
}

func (h *handler) decision(w http.ResponseWriter, decision auth.Decision) bool {
	switch decision.Rejection {
	case "":
		return true
	case auth.RejectedCooldown, auth.RejectedBudget:
		seconds := int(math.Ceil(decision.RetryAt.Sub(h.now()).Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, 429, "Too many attempts. Try again later.", nil)
	case auth.RejectedSession:
		writeError(w, 401, "Session ended. Refresh and sign in again.", nil)
	case auth.RejectedOriginalMethod:
		writeError(w, 409, "Use the original sign-in method, then add the new method in Account.", nil)
	case auth.RejectedIdentityConflict:
		writeError(w, 409, "Could not add this sign-in method.", nil)
	default:
		writeError(w, 400, "Code is invalid or expired. Request a new code.", map[string]string{"code": "Use the newest code from your email."})
	}
	return false
}

func utc(value time.Time) time.Time { return value.UTC() }
func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
