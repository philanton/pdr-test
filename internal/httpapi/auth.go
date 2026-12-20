package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
)

func (h *handler) issueSignIn(w http.ResponseWriter, r *http.Request) { h.issue(w, r, auth.SignIn) }
func (h *handler) issueLink(w http.ResponseWriter, r *http.Request)   { h.issue(w, r, auth.LinkEmail) }
func (h *handler) issue(w http.ResponseWriter, r *http.Request, intent auth.Intent) {
	var input struct {
		Email string `json:"email"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Email) == "" || len(input.Email) > 320 {
		writeError(w, 400, "Вкажіть електронну адресу.", map[string]string{"email": "Введіть адресу без імені одержувача."})
		return
	}
	binding := cookieValue(r, browserCookie)
	if !validBinding(binding) {
		var data [32]byte
		rand.Read(data[:])
		binding = base64.RawURLEncoding.EncodeToString(data[:])
	}
	result, err := h.services.Auth.IssueEmailCode(r.Context(), auth.IssueEmailCodeCommand{Email: input.Email, BrowserBinding: binding, Intent: intent, SessionCredential: credential(r)})
	if result.ChallengeID != "" {
		// A delivery error can follow committed issuance. Retain that flow's
		// browser binding too; the code itself never enters an HTTP response.
		h.setCookie(w, browserCookie, binding, result.ResendAt.Add(auth.CodeLifetime-auth.ResendCooldown))
	}
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			writeError(w, 400, "Перевірте електронну адресу.", map[string]string{"email": "Введіть коректну адресу без імені одержувача."})
			return
		}
		h.fail(w, r, err)
		return
	}
	if !h.decision(w, result.Decision) {
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		ChallengeID        string `json:"challenge_id"`
		ResendAfterSeconds int    `json:"resend_after_seconds"`
	}{result.ChallengeID, int(auth.ResendCooldown / time.Second)})
}

func validBinding(value string) bool {
	data, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(data) == 32
}

func verification(w http.ResponseWriter, r *http.Request) (auth.CompleteEmailCommand, bool) {
	var input struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
	}
	if !readJSON(w, r, &input) {
		return auth.CompleteEmailCommand{}, false
	}
	id, err := uuid(input.ChallengeID)
	if err != nil {
		writeError(w, 400, "Перевірте запит на код.", map[string]string{"challenge_id": "Отримайте новий код."})
		return auth.CompleteEmailCommand{}, false
	}
	if len(input.Code) != 6 || strings.IndexFunc(input.Code, func(r rune) bool { return r < '0' || r > '9' }) != -1 {
		writeError(w, 400, "Введіть шість цифр із листа.", map[string]string{"code": "Код має містити шість цифр, включно з початковими нулями."})
		return auth.CompleteEmailCommand{}, false
	}
	binding := cookieValue(r, browserCookie)
	if !validBinding(binding) {
		writeError(w, 400, "Отримайте код у цьому браузері.", nil)
		return auth.CompleteEmailCommand{}, false
	}
	return auth.CompleteEmailCommand{ChallengeID: id, Code: input.Code, BrowserBinding: binding, SessionCredential: credential(r)}, true
}

func (h *handler) verifySignIn(w http.ResponseWriter, r *http.Request) {
	cmd, ok := verification(w, r)
	if !ok {
		return
	}
	result, err := h.services.Auth.CompleteEmailSignIn(r.Context(), cmd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !h.decision(w, result.Decision) {
		return
	}
	h.setCookie(w, sessionCookie, result.Credential, result.CredentialExpiresAt)
	writeJSON(w, 200, session(result.Session))
}
func (h *handler) verifyLink(w http.ResponseWriter, r *http.Request) {
	cmd, ok := verification(w, r)
	if !ok {
		return
	}
	result, err := h.services.Auth.CompleteEmailLink(r.Context(), cmd)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if !h.decision(w, result.Decision) {
		return
	}
	writeJSON(w, 200, identities(result.Identities))
}
func (h *handler) identities(w http.ResponseWriter, r *http.Request) {
	result, err := h.services.Auth.Identities(r.Context(), credential(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, 200, identities(result))
}
