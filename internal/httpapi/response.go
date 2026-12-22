package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type errorDTO struct {
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	Exam    *examSummaryDTO   `json:"exam,omitempty"`
}

func writeError(c *gin.Context, status int, message string, fields map[string]string) {
	c.JSON(status, errorDTO{Message: message, Fields: fields})
}

func (h *handler) fail(c *gin.Context, err error) {
	var conflict *trainer.ExamConflict
	switch {
	case errors.As(err, &conflict):
		summary := examSummary(conflict.Exam)
		c.JSON(409, errorDTO{Message: "Exam state changed. Refresh the result.", Exam: &summary})
	case errors.Is(err, app.ErrUnauthenticated):
		writeError(c, 401, "An account session is required.", nil)
	case errors.Is(err, trainer.ErrNotFound), errors.Is(err, app.ErrObjectNotFound):
		writeError(c, 404, "Not found.", nil)
	case errors.Is(err, app.ErrActiveGuestExam):
		writeError(c, 409, "Finish the guest exam before signing in.", nil)
	case errors.Is(err, trainer.ErrConflict):
		writeError(c, 409, "A saved answer or terminal state cannot be changed.", nil)
	case errors.Is(err, trainer.ErrInvalid), errors.Is(err, auth.ErrInvalid):
		writeError(c, 400, "Check the input and select an available answer option.", nil)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(c, 503, "Service temporarily unavailable. Try again.", nil)
	default:
		status := http.StatusInternalServerError
		var temporary interface{ Temporary() bool }
		if errors.As(err, &temporary) && temporary.Temporary() {
			status = http.StatusServiceUnavailable
		}
		h.services.ReportError(c.Request.Context(), err)
		writeError(c, status, "Request failed. Please try again.", nil)
	}
}

func (h *handler) decision(c *gin.Context, decision auth.Decision) bool {
	switch decision.Rejection {
	case "":
		return true
	case auth.RejectedCooldown, auth.RejectedBudget:
		seconds := int(math.Ceil(decision.RetryAt.Sub(h.now()).Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", strconv.Itoa(seconds))
		writeError(c, 429, "Too many attempts. Try again later.", nil)
	case auth.RejectedSession:
		writeError(c, 401, "Session ended. Refresh and sign in again.", nil)
	case auth.RejectedOriginalMethod:
		writeError(c, 409, "Use the original sign-in method, then add the new method in Account.", nil)
	case auth.RejectedIdentityConflict:
		writeError(c, 409, "Could not add this sign-in method.", nil)
	default:
		writeError(c, 400, "Code is invalid or expired. Request a new code.", map[string]string{"code": "Use the newest code from your email."})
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
