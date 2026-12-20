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
		writeJSON(w, 409, errorDTO{Message: "Стан іспиту змінився. Оновіть результат.", Exam: &summary})
	case errors.Is(err, app.ErrUnauthenticated):
		writeError(w, 401, "Увійдіть в обліковий запис.", nil)
	case errors.Is(err, trainer.ErrNotFound), errors.Is(err, app.ErrObjectNotFound):
		writeError(w, 404, "Не знайдено.", nil)
	case errors.Is(err, app.ErrActiveGuestExam):
		writeError(w, 409, "Спершу завершіть гостьовий іспит.", nil)
	case errors.Is(err, trainer.ErrConflict):
		writeError(w, 409, "Збережену відповідь або завершений стан не можна змінити.", nil)
	case errors.Is(err, trainer.ErrInvalid), errors.Is(err, auth.ErrInvalid):
		writeError(w, 400, "Перевірте введені дані та оберіть доступний варіант відповіді.", nil)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(w, 503, "Сервіс тимчасово недоступний. Спробуйте ще раз.", nil)
	default:
		status := http.StatusInternalServerError
		var temporary interface{ Temporary() bool }
		if errors.As(err, &temporary) && temporary.Temporary() {
			status = http.StatusServiceUnavailable
		}
		h.services.ReportError(r.Context(), err)
		writeError(w, status, "Не вдалося виконати запит. Спробуйте ще раз.", nil)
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
		writeError(w, 429, "Забагато спроб. Спробуйте пізніше.", nil)
	case auth.RejectedSession:
		writeError(w, 401, "Сесію завершено. Оновіть сторінку та увійдіть знову.", nil)
	case auth.RejectedOriginalMethod:
		writeError(w, 409, "Увійдіть початковим способом і додайте новий у розділі облікового запису.", nil)
	case auth.RejectedIdentityConflict:
		writeError(w, 409, "Не вдалося додати цей спосіб входу.", nil)
	default:
		writeError(w, 400, "Код недійсний або термін його дії минув. Отримайте новий код.", map[string]string{"code": "Перевірте найновіший код із листа."})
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
