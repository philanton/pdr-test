// Package httpapi translates the v1 HTTP contract into application use cases.
package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/trainer"
)

type sessionService interface {
	GetSession(context.Context, string) (app.Session, error)
	Logout(context.Context, string) error
}
type examService interface {
	StartExam(context.Context, string) (app.StartExamResult, error)
	GetExam(context.Context, string, string) (trainer.ExamView, error)
	SubmitExamAnswer(context.Context, string, app.ExamAnswer) (trainer.ExamAnswerResult, error)
	AbandonExam(context.Context, string, string) (trainer.ExamView, error)
	ReviewExam(context.Context, string, string) (trainer.ReviewView, error)
}
type practiceService interface {
	Topics(context.Context, string) (trainer.TopicsView, error)
	TopicQuestions(context.Context, string, string) (trainer.TopicQuestionsView, error)
	TopicQuestion(context.Context, string, string, string) (trainer.PracticeQuestionView, error)
	SubmitPracticeAnswer(context.Context, string, trainer.PracticeSubmission) (trainer.PracticeAnswerResult, error)
}
type authService interface {
	IssueEmailCode(context.Context, auth.IssueEmailCodeCommand) (auth.IssueEmailCodeResult, error)
	CompleteEmailSignIn(context.Context, auth.CompleteEmailCommand) (app.EmailSignInResult, error)
	CompleteEmailLink(context.Context, auth.CompleteEmailCommand) (app.EmailLinkResult, error)
	Identities(context.Context, string) ([]auth.IdentityView, error)
}
type imageService interface {
	OpenImage(context.Context, string, string) (app.Image, error)
}

// Services keep handler consumers narrow. Startup can supply one app.Service
// for the four use-case fields. Error reporting is supplied by runtime wiring;
// httpapi chooses no logging framework and never reports request bodies or codes.
type Services struct {
	Sessions    sessionService
	Exams       examService
	Practice    practiceService
	Auth        authService
	Images      imageService
	ReportError func(context.Context, error)
}

type handler struct {
	services Services
	origin   string
	now      func() time.Time
}

// New registers only public v1 routes. Local test delivery is a separate,
// build-gated listener and cannot be enabled by any public-router option.
func New(origin string, services Services) (http.Handler, error) {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, fmt.Errorf("app origin: supply an exact http(s) scheme, host and optional port without a path")
	}
	if services.Sessions == nil || services.Exams == nil || services.Practice == nil || services.Auth == nil || services.Images == nil || services.ReportError == nil {
		return nil, fmt.Errorf("HTTP services: supply session, exam, practice, auth, image and error reporting consumers")
	}
	h := &handler{services: services, origin: origin, now: time.Now}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/images/{image_id}", h.image)
	mux.HandleFunc("GET /api/v1/session", h.getSession)
	mux.HandleFunc("POST /api/v1/exams", h.startExam)
	mux.HandleFunc("GET /api/v1/exams/{exam_id}", h.getExam)
	mux.HandleFunc("PUT /api/v1/exams/{exam_id}/answers/{attempt_id}", h.answerExam)
	mux.HandleFunc("POST /api/v1/exams/{exam_id}/abandon", h.abandonExam)
	mux.HandleFunc("GET /api/v1/exams/{exam_id}/review", h.reviewExam)
	mux.HandleFunc("GET /api/v1/topics", h.topics)
	mux.HandleFunc("GET /api/v1/topics/{topic_id}/questions", h.topicQuestions)
	mux.HandleFunc("GET /api/v1/topics/{topic_id}/questions/{question_id}", h.topicQuestion)
	mux.HandleFunc("POST /api/v1/practice/answers", h.answerPractice)
	mux.HandleFunc("POST /api/v1/auth/email/code", h.issueSignIn)
	mux.HandleFunc("POST /api/v1/auth/email/verify", h.verifySignIn)
	mux.HandleFunc("GET /api/v1/me/identities", h.identities)
	mux.HandleFunc("POST /api/v1/me/identities/email/code", h.issueLink)
	mux.HandleFunc("POST /api/v1/me/identities/email/verify", h.verifyLink)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut} {
			probe := r.Clone(r.Context())
			probe.Method = method
			if _, pattern := mux.Handler(probe); pattern != "" && pattern != "/" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, 405, "Цей метод запиту не підтримується.", nil)
			return
		}
		writeError(w, http.StatusNotFound, "Не знайдено.", nil)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !h.sameOrigin(r) {
			writeError(w, http.StatusForbidden, "Запит має надходити з цього застосунку.", nil)
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}
