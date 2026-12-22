package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/philanton/pdr-test/internal/auth"
)

func (h *handler) issueSignIn(c *gin.Context) { h.issue(c, auth.SignIn) }
func (h *handler) issueLink(c *gin.Context)   { h.issue(c, auth.LinkEmail) }
func (h *handler) issue(c *gin.Context, intent auth.Intent) {
	var input struct {
		Email string `json:"email"`
	}
	if !readJSON(c, &input) {
		return
	}
	if strings.TrimSpace(input.Email) == "" || len(input.Email) > 320 {
		writeError(c, 400, "Supply an email address.", map[string]string{"email": "Enter an email address without a display name."})
		return
	}
	binding := cookieValue(c.Request, browserCookie)
	if !validBinding(binding) {
		var data [32]byte
		rand.Read(data[:])
		binding = base64.RawURLEncoding.EncodeToString(data[:])
	}
	result, err := h.services.Auth.IssueEmailCode(c.Request.Context(), auth.IssueEmailCodeCommand{Email: input.Email, BrowserBinding: binding, Intent: intent, SessionCredential: credential(c.Request)})
	if result.ChallengeID != "" {
		// A delivery error can follow committed issuance. Retain that flow's
		// browser binding too; the code itself never enters an HTTP response.
		h.setCookie(c, browserCookie, binding, result.ResendAt.Add(auth.CodeLifetime-auth.ResendCooldown))
	}
	if err != nil {
		if errors.Is(err, auth.ErrInvalid) {
			writeError(c, 400, "Check the email address.", map[string]string{"email": "Enter a valid email address without a display name."})
			return
		}
		h.fail(c, err)
		return
	}
	if !h.decision(c, result.Decision) {
		return
	}
	c.JSON(http.StatusAccepted, struct {
		ChallengeID        string `json:"challenge_id"`
		ResendAfterSeconds int    `json:"resend_after_seconds"`
	}{result.ChallengeID, int(auth.ResendCooldown / time.Second)})
}

func validBinding(value string) bool {
	data, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(data) == 32
}

func verification(c *gin.Context) (auth.CompleteEmailCommand, bool) {
	var input struct {
		ChallengeID string `json:"challenge_id"`
		Code        string `json:"code"`
	}
	if !readJSON(c, &input) {
		return auth.CompleteEmailCommand{}, false
	}
	id, err := uuid(input.ChallengeID)
	if err != nil {
		writeError(c, 400, "Check the code challenge.", map[string]string{"challenge_id": "Request a new code."})
		return auth.CompleteEmailCommand{}, false
	}
	if len(input.Code) != 6 || strings.IndexFunc(input.Code, func(r rune) bool { return r < '0' || r > '9' }) != -1 {
		writeError(c, 400, "Enter the six digits from your email.", map[string]string{"code": "Supply six digits, including leading zeroes."})
		return auth.CompleteEmailCommand{}, false
	}
	binding := cookieValue(c.Request, browserCookie)
	if !validBinding(binding) {
		writeError(c, 400, "Request the code in this browser.", nil)
		return auth.CompleteEmailCommand{}, false
	}
	return auth.CompleteEmailCommand{ChallengeID: id, Code: input.Code, BrowserBinding: binding, SessionCredential: credential(c.Request)}, true
}

func (h *handler) verifySignIn(c *gin.Context) {
	cmd, ok := verification(c)
	if !ok {
		return
	}
	result, err := h.services.Auth.CompleteEmailSignIn(c.Request.Context(), cmd)
	if err != nil {
		h.fail(c, err)
		return
	}
	if !h.decision(c, result.Decision) {
		return
	}
	h.setCookie(c, sessionCookie, result.Credential, result.CredentialExpiresAt)
	c.JSON(200, session(result.Session))
}
func (h *handler) verifyLink(c *gin.Context) {
	cmd, ok := verification(c)
	if !ok {
		return
	}
	result, err := h.services.Auth.CompleteEmailLink(c.Request.Context(), cmd)
	if err != nil {
		h.fail(c, err)
		return
	}
	if !h.decision(c, result.Decision) {
		return
	}
	c.JSON(200, identities(result.Identities))
}
func (h *handler) identities(c *gin.Context) {
	result, err := h.services.Auth.Identities(c.Request.Context(), credential(c.Request))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(200, identities(result))
}
