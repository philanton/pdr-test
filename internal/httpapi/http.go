// Package httpapi translates the v1 HTTP contract into application use cases.
package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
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
	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	_ = router.SetTrustedProxies(nil)
	router.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !h.sameOrigin(c.Request) {
			writeError(c, 403, "Request must originate from the configured app origin.", nil)
			c.Abort()
			return
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				h.services.ReportError(c.Request.Context(), fmt.Errorf("HTTP handler panic"))
				if !c.Writer.Written() {
					writeError(c, 500, "Request failed. Please try again.", nil)
				}
				c.Abort()
			}
		}()
		c.Next()
	})
	router.NoRoute(func(c *gin.Context) { writeError(c, 404, "Not found.", nil) })
	router.NoMethod(func(c *gin.Context) { writeError(c, 405, "Request method is not supported.", nil) })
	router.GET("/api/v1/images/:image_id", h.image)
	router.HEAD("/api/v1/images/:image_id", h.image)
	router.GET("/api/v1/session", h.getSession)
	router.HEAD("/api/v1/session", h.getSession)
	router.POST("/api/v1/exams", h.startExam)
	router.GET("/api/v1/exams/:exam_id", h.getExam)
	router.HEAD("/api/v1/exams/:exam_id", h.getExam)
	router.PUT("/api/v1/exams/:exam_id/answers/:attempt_id", h.answerExam)
	router.POST("/api/v1/exams/:exam_id/abandon", h.abandonExam)
	router.GET("/api/v1/exams/:exam_id/review", h.reviewExam)
	router.HEAD("/api/v1/exams/:exam_id/review", h.reviewExam)
	router.GET("/api/v1/topics", h.topics)
	router.HEAD("/api/v1/topics", h.topics)
	router.GET("/api/v1/topics/:topic_id/questions", h.topicQuestions)
	router.HEAD("/api/v1/topics/:topic_id/questions", h.topicQuestions)
	router.GET("/api/v1/topics/:topic_id/questions/:question_id", h.topicQuestion)
	router.HEAD("/api/v1/topics/:topic_id/questions/:question_id", h.topicQuestion)
	router.POST("/api/v1/practice/answers", h.answerPractice)
	router.POST("/api/v1/auth/email/code", h.issueSignIn)
	router.POST("/api/v1/auth/email/verify", h.verifySignIn)
	router.GET("/api/v1/me/identities", h.identities)
	router.HEAD("/api/v1/me/identities", h.identities)
	router.POST("/api/v1/me/identities/email/code", h.issueLink)
	router.POST("/api/v1/me/identities/email/verify", h.verifyLink)
	router.POST("/api/v1/auth/logout", h.logout)
	return router, nil
}
