package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/httpapi"
	"github.com/philanton/pdr-test/internal/trainer"
)

const (
	origin      = "https://pdr.example.test"
	examID      = "11111111-1111-4111-8111-111111111111"
	attemptID   = "22222222-2222-4222-8222-222222222222"
	questionID  = "33333333-3333-4333-8333-333333333333"
	topicID     = "44444444-4444-4444-8444-444444444444"
	challengeID = "55555555-5555-4555-8555-555555555555"
	bankID      = "66666666-6666-4666-8666-666666666666"
)

var binding = base64.RawURLEncoding.EncodeToString(make([]byte, 32))

type fake struct {
	t              *testing.T
	wantContext    context.Context
	err            error
	panicValue     any
	imageBody      io.ReadCloser
	reportedError  error
	decision       auth.Decision
	calls          []string
	reports        int
	created        bool
	practiceReplay bool
	now            time.Time
	expires        time.Time
	issue          auth.IssueEmailCodeCommand
	verify         auth.CompleteEmailCommand
	answer         app.ExamAnswer
	practice       trainer.PracticeSubmission
}

func (f *fake) call(ctx context.Context, name, credential string) error {
	f.t.Helper()
	if ctx != f.wantContext {
		f.t.Fatal("request context was replaced")
	}
	if credential != "incoming-credential" {
		f.t.Fatalf("credential was not forwarded for %s", name)
	}
	f.calls = append(f.calls, name)
	if f.panicValue != nil {
		panic(f.panicValue)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return f.err
}
func (f *fake) question() trainer.QuestionView {
	return trainer.QuestionView{ID: questionID, Position: 1, Content: trainer.QuestionContent{Prompt: "Synthetic question", Images: []trainer.QuestionImage{{ID: bankID, Position: 1}}, Options: []trainer.AnswerOption{{Position: 1, Text: "First"}, {Position: 2, Text: "Second"}}}}
}
func (f *fake) OpenImage(ctx context.Context, c, id string) (app.Image, error) {
	body := f.imageBody
	if body == nil {
		body = io.NopCloser(strings.NewReader("png"))
	}
	return app.Image{Object: app.Object{Body: body, Size: 3}, ContentType: "image/png"}, f.call(ctx, "image", c)
}
func (f *fake) summary() trainer.ExamSummary {
	return trainer.ExamSummary{ID: examID, State: trainer.ExamActive, StartedAt: f.now, DeadlineAt: f.now.Add(trainer.ExamDuration), ServerTime: f.now, TotalQuestions: 20}
}
func (f *fake) exam() trainer.ExamView {
	return trainer.ExamView{Summary: f.summary(), Slots: []trainer.ExamSlotView{{AttemptID: attemptID, Position: 1, Question: f.question()}}}
}
func (f *fake) feedback() trainer.Feedback {
	return trainer.Feedback{AnswerPosition: 2, CorrectAnswerPosition: 2, Correct: true, Unsure: true, SubmittedAt: f.now}
}
func (f *fake) GetSession(ctx context.Context, c string) (app.Session, error) {
	return app.Session{Kind: app.Guest, ActiveExamID: examID}, f.call(ctx, "session", c)
}
func (f *fake) Logout(ctx context.Context, c string) error { return f.call(ctx, "logout", c) }
func (f *fake) StartExam(ctx context.Context, c string) (app.StartExamResult, error) {
	result := app.StartExamResult{StartExamResult: trainer.StartExamResult{Exam: f.exam(), Created: f.created}}
	if f.created {
		result.Credential = "new-guest-secret"
		result.CredentialExpiresAt = f.expires
	}
	return result, f.call(ctx, "start", c)
}
func (f *fake) GetExam(ctx context.Context, c, id string) (trainer.ExamView, error) {
	if id != examID {
		f.t.Fatal("wrong exam ID")
	}
	return f.exam(), f.call(ctx, "exam", c)
}
func (f *fake) SubmitExamAnswer(ctx context.Context, c string, cmd app.ExamAnswer) (trainer.ExamAnswerResult, error) {
	f.answer = cmd
	return trainer.ExamAnswerResult{Feedback: f.feedback(), Exam: f.summary()}, f.call(ctx, "answer", c)
}
func (f *fake) AbandonExam(ctx context.Context, c, id string) (trainer.ExamView, error) {
	return f.exam(), f.call(ctx, "abandon", c)
}
func (f *fake) ReviewExam(ctx context.Context, c, id string) (trainer.ReviewView, error) {
	return trainer.ReviewView{ExamID: id, Items: []trainer.ReviewAnswer{{Position: 1, Question: f.question(), Feedback: f.feedback()}}}, f.call(ctx, "review", c)
}
func (f *fake) Topics(ctx context.Context, c string) (trainer.TopicsView, error) {
	return trainer.TopicsView{BankVersionID: bankID, Progress: trainer.Progress{Total: 2, Unanswered: 2}, Topics: []trainer.TopicProgressView{{Topic: trainer.Topic{ID: topicID, Number: 1, Title: "Synthetic"}, Progress: trainer.Progress{Total: 2, Unanswered: 2}}}}, f.call(ctx, "topics", c)
}
func (f *fake) TopicQuestions(ctx context.Context, c, id string) (trainer.TopicQuestionsView, error) {
	return trainer.TopicQuestionsView{TopicID: id, ProgressView: trainer.ProgressView{Progress: trainer.Progress{Total: 1, Unanswered: 1}, Questions: []trainer.QuestionResult{{QuestionID: questionID, Position: 1, LatestResult: trainer.ResultUnanswered}}}}, f.call(ctx, "manifest", c)
}
func (f *fake) TopicQuestion(ctx context.Context, c, topic, id string) (trainer.PracticeQuestionView, error) {
	if topic != topicID || id != questionID {
		f.t.Fatal("wrong topic detail IDs")
	}
	return trainer.PracticeQuestionView{Question: f.question(), LatestResult: trainer.ResultWrongUnsure}, f.call(ctx, "detail", c)
}
func (f *fake) SubmitPracticeAnswer(ctx context.Context, c string, submission trainer.PracticeSubmission) (trainer.PracticeAnswerResult, error) {
	f.practice = submission
	return trainer.PracticeAnswerResult{ID: submission.ID, Replay: f.practiceReplay, Feedback: f.feedback(), LatestResult: trainer.ResultCorrectUnsure, TopicProgress: trainer.Progress{Total: 2, CorrectUnsure: 1, Unanswered: 1}, OverallProgress: trainer.Progress{Total: 2, CorrectUnsure: 1, Unanswered: 1}}, f.call(ctx, "practice", c)
}
func (f *fake) IssueEmailCode(ctx context.Context, cmd auth.IssueEmailCodeCommand) (auth.IssueEmailCodeResult, error) {
	f.issue = cmd
	result := auth.IssueEmailCodeResult{Decision: f.decision}
	if f.decision.Rejection == "" {
		result.ChallengeID = challengeID
		result.ResendAt = f.now.Add(auth.ResendCooldown)
	}
	return result, f.call(ctx, "issue", cmd.SessionCredential)
}
func (f *fake) CompleteEmailSignIn(ctx context.Context, cmd auth.CompleteEmailCommand) (app.EmailSignInResult, error) {
	f.verify = cmd
	return app.EmailSignInResult{Decision: f.decision, SessionResult: app.SessionResult{Session: app.Session{Kind: app.Account, LastEndedExamID: examID}, Credential: "new-account-secret", CredentialExpiresAt: f.expires}}, f.call(ctx, "sign-in", cmd.SessionCredential)
}
func (f *fake) CompleteEmailLink(ctx context.Context, cmd auth.CompleteEmailCommand) (app.EmailLinkResult, error) {
	f.verify = cmd
	email := "linked@example.test"
	return app.EmailLinkResult{Decision: f.decision, Identities: []auth.IdentityView{{Provider: "email", DisplayEmail: &email}}}, f.call(ctx, "link", cmd.SessionCredential)
}
func (f *fake) Identities(ctx context.Context, c string) ([]auth.IdentityView, error) {
	return []auth.IdentityView{{Provider: "email"}}, f.call(ctx, "identities", c)
}

func fixture(t *testing.T) (http.Handler, *fake) {
	t.Helper()
	now := time.Now().UTC()
	f := &fake{t: t, now: now, expires: now.Add(auth.GuestSessionLifetime), created: true}
	h, err := httpapi.New(origin, httpapi.Services{Sessions: f, Exams: f, Practice: f, Auth: f, Images: f, ReportError: func(ctx context.Context, err error) {
		if ctx != f.wantContext {
			t.Fatal("report context replaced")
		}
		f.reports++
		f.reportedError = err
	}})
	if err != nil {
		t.Fatal(err)
	}
	return h, f
}
func request(f *fake, method, path, body string) *http.Request {
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.Header.Set("Origin", origin)
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: "__Host-pdr_session", Value: "incoming-credential"})
	r.AddCookie(&http.Cookie{Name: "__Host-pdr_browser", Value: binding})
	r = r.WithContext(context.WithValue(r.Context(), struct{}{}, "request"))
	f.wantContext = r.Context()
	return r
}
func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func object(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("not JSON: status=%d body=%q", w.Code, w.Body.String())
	}
	return result
}

func TestRoutesContextStatusAndSafeDTOs(t *testing.T) {
	verifyBody := fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, challengeID)
	for _, test := range []struct {
		method, path, body, call string
		status                   int
	}{
		{"GET", "/api/v1/session", "", "session", 200},
		{"POST", "/api/v1/exams", "", "start", 201},
		{"GET", "/api/v1/exams/" + examID, "", "exam", 200},
		{"PUT", "/api/v1/exams/" + examID + "/answers/" + attemptID, `{"answer_position":2,"unsure":true}`, "answer", 200},
		{"POST", "/api/v1/exams/" + examID + "/abandon", "", "abandon", 200},
		{"GET", "/api/v1/exams/" + examID + "/review", "", "review", 200},
		{"GET", "/api/v1/topics", "", "topics", 200},
		{"GET", "/api/v1/topics/" + topicID + "/questions", "", "manifest", 200},
		{"GET", "/api/v1/topics/" + topicID + "/questions/" + questionID, "", "detail", 200},
		{"POST", "/api/v1/practice/answers", fmt.Sprintf(`{"id":%q,"question_id":%q,"answer_position":2,"unsure":true}`, attemptID, questionID), "practice", 201},
		{"POST", "/api/v1/auth/email/code", `{"email":"learner@example.test"}`, "issue", 202},
		{"POST", "/api/v1/auth/email/verify", verifyBody, "sign-in", 200},
		{"GET", "/api/v1/me/identities", "", "identities", 200},
		{"POST", "/api/v1/me/identities/email/code", `{"email":"linked@example.test"}`, "issue", 202},
		{"POST", "/api/v1/me/identities/email/verify", verifyBody, "link", 200},
		{"POST", "/api/v1/auth/logout", "", "logout", 204},
	} {
		t.Run(test.call+test.path, func(t *testing.T) {
			h, f := fixture(t)
			w := serve(h, request(f, test.method, test.path, test.body))
			if w.Code != test.status || len(f.calls) != 1 || f.calls[0] != test.call {
				t.Fatalf("status=%d calls=%v body=%s", w.Code, f.calls, w.Body.String())
			}
			if w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("private response is cacheable")
			}
			if test.status == 204 {
				if w.Body.Len() != 0 {
					t.Fatal("logout returned a body")
				}
				return
			}
			data := object(t, w)
			for _, secret := range []string{"new-guest-secret", "new-account-secret", "incoming-credential", "ProvenGuestSessionID", "CredentialExpiresAt", "storage_key", "subject", "AccountID"} {
				if strings.Contains(w.Body.String(), secret) {
					t.Fatalf("unsafe response field: %s", secret)
				}
			}
			if _, ok := data["credential"]; ok {
				t.Fatal("credential entered JSON")
			}
			if test.call == "exam" || test.call == "start" || test.call == "abandon" {
				if data["ended_at"] != nil || data["score"] != nil || data["end_reason"] != nil {
					t.Fatal("active exam nullable fields absent or incorrect")
				}
				slot := data["slots"].([]any)[0].(map[string]any)
				if value, ok := slot["feedback"]; !ok || value != nil {
					t.Fatal("unanswered feedback must be null")
				}
				q := slot["question"].(map[string]any)
				if _, ok := q["correct_answer_position"]; ok {
					t.Fatal("solution leaked before submission")
				}
				if q["images"] == nil {
					t.Fatal("images must be an array")
				}
				image := q["images"].([]any)[0].(map[string]any)
				if image["url"] != "/api/v1/images/"+bankID || image["alt"] != nil {
					t.Fatal("image URL or nullable alt violates the contract")
				}
			}
			if test.call == "answer" {
				if _, ok := data["slots"]; ok {
					t.Fatal("answer returned a ticket")
				}
				if data["feedback"].(map[string]any)["correct_answer_position"] != float64(2) {
					t.Fatal("feedback lost solution")
				}
			}
			if test.call == "manifest" {
				q := data["questions"].([]any)[0].(map[string]any)
				if len(q) != 3 || q["id"] != questionID {
					t.Fatal("manifest contains more than compact status")
				}
			}
			if test.call == "issue" && data["resend_after_seconds"] != float64(60) {
				t.Fatal("wrong resend cooldown")
			}
			if test.call == "sign-in" || test.call == "link" {
				if f.verify.Code != "012345" || f.verify.BrowserBinding != binding {
					t.Fatal("verification lost leading zero or browser binding")
				}
			}
		})
	}
}

func TestCookiesAreHostOnlySecureAndSavedExpiryAligned(t *testing.T) {
	for _, route := range []string{"start", "sign-in"} {
		t.Run(route, func(t *testing.T) {
			h, f := fixture(t)
			method, path, body := "POST", "/api/v1/exams", ""
			if route == "sign-in" {
				path = "/api/v1/auth/email/verify"
				body = fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, challengeID)
				f.expires = f.now.Add(auth.AccountSessionLifetime)
			}
			w := serve(h, request(f, method, path, body))
			cookies := w.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatal("expected one new credential cookie")
			}
			c := cookies[0]
			if c.Name != "__Host-pdr_session" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.Expires.Unix() != f.expires.Unix() || c.MaxAge <= 0 {
				t.Fatal("cookie attributes or persisted expiry incorrect")
			}
			f.err = errors.New("failed commit")
			w = serve(h, request(f, method, path, body))
			if len(w.Result().Cookies()) != 0 {
				t.Fatal("failed operation published credential cookie")
			}
		})
	}
	h, f := fixture(t)
	w := serve(h, request(f, "POST", "/api/v1/auth/logout", ""))
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != -1 || !cookies[0].Secure || cookies[0].Value != "" {
		t.Fatal("logout did not clear only the credential")
	}
}

func TestOriginAndRefererChecksCoverBrowserWrites(t *testing.T) {
	for _, test := range []struct {
		name, origin, referer string
		omit                  bool
		want                  int
	}{
		{"exact", origin, "", false, 201}, {"missing", "", "", true, 403}, {"null", "null", origin + "/", false, 403},
		{"evil", "https://evil.example", origin + "/", false, 403}, {"wrong-port", origin + ":444", "", false, 403},
		{"referer", "", origin + "/page?x=1", true, 201}, {"evil-referer", "", "https://evil.example/page", true, 403},
		{"userinfo", "", "https://evil@pdr.example.test/page", true, 403},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, f := fixture(t)
			r := request(f, "POST", "/api/v1/exams", "")
			r.Header.Del("Origin")
			if !test.omit {
				r.Header.Set("Origin", test.origin)
			}
			if test.referer != "" {
				r.Header.Set("Referer", test.referer)
			}
			w := serve(h, r)
			if w.Code != test.want {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			if test.want == 403 && len(f.calls) != 0 {
				t.Fatal("untrusted origin reached app")
			}
		})
	}
	h, f := fixture(t)
	r := request(f, "POST", "/api/v1/exams", "")
	r.Header.Add("Origin", origin)
	if w := serve(h, r); w.Code != 403 {
		t.Fatal("duplicate Origin accepted")
	}
}

func TestMalformedAndUntrustedFieldsNeverReachApp(t *testing.T) {
	path := "/api/v1/exams/" + examID + "/answers/" + attemptID
	for _, body := range []string{`null`, `[]`, `{}`, `{"answer_position":2}`, `{"answer_position":2,"unsure":null}`, `{"answer_position":0,"unsure":false}`, `{"answer_position":6,"unsure":false}`, `{"answer_position":2,"unsure":false,"owner":"someone"}`, `{"answer_position":2,"unsure":false,"submitted_at":"2026-01-01"}`, `{"answer_position":1,"answer_position":2,"unsure":false}`, `{"answer_position":2,"unsure":false} {}`, `{"answer_position":"2","unsure":false}`, strings.Repeat(" ", 17000) + `{}`} {
		h, f := fixture(t)
		w := serve(h, request(f, "PUT", path, body))
		if w.Code != 400 || len(f.calls) != 0 {
			t.Fatalf("invalid body reached app: status=%d", w.Code)
		}
	}
	h, f := fixture(t)
	r := request(f, "PUT", path, `{"answer_position":2,"unsure":false}`)
	r.Header.Set("Content-Type", "text/plain")
	if w := serve(h, r); w.Code != 400 || len(f.calls) != 0 {
		t.Fatal("wrong media type accepted")
	}
	h, f = fixture(t)
	w := serve(h, request(f, "GET", "/api/v1/exams/not-a-uuid", ""))
	if w.Code != 400 || object(t, w)["fields"] == nil {
		t.Fatal("invalid UUID lacks validation hint")
	}
}

type temporaryError struct{}

func (temporaryError) Error() string   { return "private upstream detail" }
func (temporaryError) Temporary() bool { return true }

func TestErrorMappingTerminalConflictAndReplayShape(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		report int
	}{{app.ErrUnauthenticated, 401, 0}, {trainer.ErrNotFound, 404, 0}, {app.ErrActiveGuestExam, 409, 0}, {trainer.ErrConflict, 409, 0}, {trainer.ErrInvalid, 400, 0}, {auth.ErrInvalid, 400, 0}, {trainer.ErrInvalidState, 500, 1}, {errors.New("private database detail"), 500, 1}, {context.DeadlineExceeded, 503, 0}, {temporaryError{}, 503, 1}} {
		h, f := fixture(t)
		f.err = test.err
		w := serve(h, request(f, "GET", "/api/v1/exams/"+examID, ""))
		if w.Code != test.status || f.reports != test.report || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("error mapping: status=%d reports=%d", w.Code, f.reports)
		}
	}
	h, f := fixture(t)
	terminal := f.summary()
	terminal.State = trainer.ExamFailed
	terminal.EndReason = trainer.EndExpired
	ended := terminal.DeadlineAt
	terminal.EndedAt = &ended
	score := 0
	terminal.Score = &score
	f.err = &trainer.ExamConflict{Exam: terminal, Cause: trainer.ErrConflict}
	path := "/api/v1/exams/" + examID + "/answers/" + attemptID
	body := `{"answer_position":2,"unsure":true}`
	w := serve(h, request(f, "PUT", path, body))
	data := object(t, w)
	if w.Code != 409 || data["exam"].(map[string]any)["end_reason"] != "expired" {
		t.Fatal("deadline conflict lost authoritative summary")
	}
	if _, ok := data["feedback"]; ok {
		t.Fatal("rejected fresh answer exposed feedback")
	}
	f.err = nil
	first := serve(h, request(f, "PUT", path, body))
	replay := serve(h, request(f, "PUT", path, body))
	if first.Code != 200 || first.Body.String() != replay.Body.String() {
		t.Fatal("accepted exact replay used a different wire shape")
	}
}

func TestAuthDecisionsAndPracticeReplayStatus(t *testing.T) {
	for _, test := range []struct {
		rejection auth.Rejection
		status    int
	}{{auth.RejectedVerification, 400}, {auth.RejectedSession, 401}, {auth.RejectedCooldown, 429}, {auth.RejectedBudget, 429}, {auth.RejectedOriginalMethod, 409}, {auth.RejectedIdentityConflict, 409}} {
		h, f := fixture(t)
		f.decision = auth.Decision{Rejection: test.rejection, RetryAt: f.now.Add(time.Minute)}
		w := serve(h, request(f, "POST", "/api/v1/auth/email/verify", fmt.Sprintf(`{"challenge_id":%q,"code":"012345"}`, challengeID)))
		if w.Code != test.status || len(w.Result().Cookies()) != 0 {
			t.Fatalf("rejected verification status=%d", w.Code)
		}
		if test.status == 429 && w.Header().Get("Retry-After") == "" {
			t.Fatal("rate rejection lacks Retry-After")
		}
	}
	h, f := fixture(t)
	f.practiceReplay = true
	w := serve(h, request(f, "POST", "/api/v1/practice/answers", fmt.Sprintf(`{"id":%q,"question_id":%q,"answer_position":2,"unsure":false}`, attemptID, questionID)))
	if w.Code != 200 || f.practice.Unsure || f.practice.ID != attemptID {
		t.Fatal("practice replay mapping or explicit false lost")
	}
}

func TestResumeAndSessionReadDoNotIssueCredentialCookies(t *testing.T) {
	h, f := fixture(t)
	f.created = false
	for _, route := range []struct{ method, path string }{{"POST", "/api/v1/exams"}, {"GET", "/api/v1/session"}} {
		w := serve(h, request(f, route.method, route.path, ""))
		if w.Code != 200 || len(w.Result().Cookies()) != 0 {
			t.Fatal("resume/session read issued a new cookie or wrong status")
		}
	}
}

func TestPublicImageRouteAndHEAD(t *testing.T) {
	for _, method := range []string{"GET", "HEAD"} {
		h, f := fixture(t)
		w := serve(h, request(f, method, "/api/v1/images/"+bankID, ""))
		if w.Code != 200 || len(f.calls) != 1 || f.calls[0] != "image" || w.Header().Get("Content-Type") != "image/png" {
			t.Fatal("public image route did not delegate")
		}
		if method == "HEAD" && w.Body.Len() != 0 {
			t.Fatal("HEAD returned image bytes")
		}
	}
}

func TestPublicRouterHasNoGoogleOrPrivateMailboxEvenWithLocalSettings(t *testing.T) {
	t.Setenv("PDR_LOCAL_MODE", "true")
	t.Setenv("LOCAL_MODE", "true")
	for _, path := range []string{"/_local/email-code?email=test@example.test", "/api/v1/_local/email-code", "/api/v1/auth/google/start", "/api/v1/auth/google/callback"} {
		h, f := fixture(t)
		w := serve(h, request(f, "GET", path, ""))
		if w.Code != 404 || len(f.calls) != 0 {
			t.Fatalf("unregistered private/provider route was exposed: %s", path)
		}
	}
	h, f := fixture(t)
	w := serve(h, request(f, "DELETE", "/api/v1/session", ""))
	if w.Code != 405 || !strings.Contains(w.Header().Get("Allow"), "GET") {
		t.Fatal("known route method mismatch lacks JSON 405/Allow")
	}
}

func TestAPIErrorMessagesAndHintsAreEnglish(t *testing.T) {
	h, f := fixture(t)
	for _, test := range []struct {
		method, path, body string
		err                error
	}{
		{"GET", "/api/v1/exams/" + examID, "", trainer.ErrNotFound},
		{"GET", "/api/v1/exams/" + examID, "", trainer.ErrConflict},
		{"GET", "/api/v1/topics", "", app.ErrUnauthenticated},
		{"POST", "/api/v1/auth/email/code", `{"email":""}`, nil},
		{"PUT", "/api/v1/exams/" + examID + "/answers/" + attemptID, `{}`, nil},
	} {
		f.err = test.err
		w := serve(h, request(f, test.method, test.path, test.body))
		for _, r := range w.Body.String() {
			if r >= 'А' && r <= 'я' || r == 'і' || r == 'ї' || r == 'є' || r == 'І' || r == 'Ї' || r == 'Є' {
				t.Fatal("API error contains Ukrainian UI copy")
			}
		}
	}
}

func TestRouterRecoveryHidesPanicAndKeepsRequestContext(t *testing.T) {
	h, f := fixture(t)
	f.panicValue = "private panic detail"
	w := serve(h, request(f, "GET", "/api/v1/session", ""))
	if w.Code != 500 || f.reports != 1 || object(t, w)["message"] != "Request failed. Please try again." {
		t.Fatalf("unsafe panic response: status=%d reports=%d body=%s", w.Code, f.reports, w.Body.String())
	}
	if strings.Contains(f.reportedError.Error(), "private") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("panic detail escaped or private response became cacheable")
	}
}

type failingImageBody struct{ closed bool }

func (*failingImageBody) Read([]byte) (int, error) {
	return 0, errors.New("private image stream failure")
}
func (b *failingImageBody) Close() error { b.closed = true; return nil }

func TestRouterPreservesImageAbortAndClosesStream(t *testing.T) {
	h, f := fixture(t)
	body := &failingImageBody{}
	f.imageBody = body
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Fatalf("router swallowed image abort: %v", recovered)
		}
		if !body.closed || f.reports != 1 {
			t.Fatalf("image stream cleanup/reporting: closed=%t reports=%d", body.closed, f.reports)
		}
	}()
	serve(h, request(f, "GET", "/api/v1/images/"+bankID, ""))
}

func TestPublicReadRoutesKeepHEADStatusAndHeaders(t *testing.T) {
	for _, path := range []string{
		"/api/v1/session",
		"/api/v1/exams/" + examID,
		"/api/v1/exams/" + examID + "/review",
		"/api/v1/topics",
		"/api/v1/topics/" + topicID + "/questions",
		"/api/v1/topics/" + topicID + "/questions/" + questionID,
		"/api/v1/me/identities",
		"/api/v1/images/" + bankID,
	} {
		t.Run(path, func(t *testing.T) {
			h, f := fixture(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				f.wantContext = r.Context()
				h.ServeHTTP(w, r)
			}))
			defer server.Close()
			var getHeaders http.Header
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				r, err := http.NewRequest(method, server.URL+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				r.AddCookie(&http.Cookie{Name: "__Host-pdr_session", Value: "incoming-credential"})
				response, err := server.Client().Do(r)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil {
					t.Fatal(err)
				}
				if response.StatusCode != 200 {
					t.Fatalf("%s status=%d", method, response.StatusCode)
				}
				if method == http.MethodGet {
					getHeaders = response.Header
					if len(body) == 0 {
						t.Fatal("GET lost response body")
					}
					continue
				}
				if len(body) != 0 {
					t.Fatal("HEAD returned a body")
				}
				for _, name := range []string{"Content-Type", "Cache-Control", "X-Content-Type-Options", "Cross-Origin-Resource-Policy"} {
					if response.Header.Get(name) != getHeaders.Get(name) {
						t.Fatalf("HEAD changed %s", name)
					}
				}
			}
		})
	}
}

func TestPublicHandlerPreservesCanceledRequestContext(t *testing.T) {
	h, f := fixture(t)
	r := request(f, http.MethodGet, "/api/v1/exams/"+examID, "")
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	r = r.WithContext(ctx)
	f.wantContext = ctx
	w := serve(h, r)
	if w.Code != 503 || len(f.calls) != 1 || f.reports != 0 {
		t.Fatalf("canceled request changed: status=%d calls=%v reports=%d", w.Code, f.calls, f.reports)
	}
}
