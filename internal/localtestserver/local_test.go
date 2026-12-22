//go:build pdr_local

package localtestserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/auth/localmail"
	"github.com/philanton/pdr-test/internal/localtestserver"
)

type issuanceStore struct{ now time.Time }

func (s issuanceStore) Now(context.Context) (time.Time, error) { return s.now, nil }
func (issuanceStore) LockSession(context.Context, auth.Digest) (*auth.Session, error) {
	return nil, nil
}
func (issuanceStore) LockFlow(context.Context, auth.Flow) (*auth.Challenge, error) { return nil, nil }
func (issuanceStore) LockEmailBudget(context.Context, string) error                { return nil }
func (issuanceStore) IssuancesSince(context.Context, string, time.Time) ([]time.Time, error) {
	return nil, nil
}
func (issuanceStore) InsertChallenge(context.Context, auth.Challenge) error { return nil }

func delivery(t *testing.T, now time.Time, email string) auth.Delivery {
	t.Helper()
	service, err := auth.NewService(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	_, pending, err := service.IssueEmailCode(t.Context(), issuanceStore{now: now}, auth.IssueEmailCodeCommand{Email: email, BrowserBinding: "test-browser-binding", Intent: auth.SignIn})
	if err != nil {
		t.Fatal(err)
	}
	return pending
}
func start(t *testing.T, endpoint *localtestserver.Endpoint) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(endpoint.Handler)
	_ = server.Listener.Close()
	server.Listener = endpoint.Listener
	server.Start()
	t.Cleanup(server.Close)
	return server
}
func get(t *testing.T, client *http.Client, url string) (*http.Response, []byte) {
	t.Helper()
	response, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("private mailbox response can be cached")
	}
	return response, body
}

func TestLocalBuildRequiresExplicitOptInAndNumericLoopback(t *testing.T) {
	mailbox := localmail.New(time.Now)
	if endpoint, err := localtestserver.Open(t.Context(), localtestserver.Options{Mailbox: mailbox, Address: "127.0.0.1:0"}); endpoint != nil || !errors.Is(err, localtestserver.ErrDisabled) {
		t.Fatal("local build enabled mailbox without opt-in")
	}
	for _, address := range []string{"0.0.0.0:0", ":0", "[::]:0", "192.168.1.2:0", "localhost:0", "example.test:80", "[fe80::1%lo0]:0"} {
		endpoint, err := localtestserver.Open(t.Context(), localtestserver.Options{Enabled: true, Address: address, Mailbox: mailbox})
		if err == nil || endpoint != nil {
			t.Fatalf("unsafe local address accepted: %s", address)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if endpoint, err := localtestserver.Open(ctx, localtestserver.Options{Enabled: true, Address: "127.0.0.1:0", Mailbox: mailbox}); endpoint != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("local listener ignored cancellation")
	}
}

func TestOnlyLatestUnexpiredDeliveredCodeIsReturned(t *testing.T) {
	now := time.Now().UTC()
	var clock atomic.Int64
	clock.Store(now.UnixNano())
	mailbox := localmail.New(func() time.Time { return time.Unix(0, clock.Load()) })
	old := delivery(t, now, "recipient@example.test")
	newest := delivery(t, now.Add(time.Minute), "recipient@example.test")
	if err := mailbox.Send(t.Context(), newest); err != nil {
		t.Fatal(err)
	}
	if err := mailbox.Send(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	endpoint, err := localtestserver.Open(t.Context(), localtestserver.Options{Enabled: true, Address: "127.0.0.1:0", Mailbox: mailbox})
	if err != nil {
		t.Fatal(err)
	}
	server := start(t, endpoint)
	response, body := get(t, server.Client(), server.URL+"/_local/email-code?email=recipient%40example.test")
	if response.StatusCode != 200 {
		t.Fatalf("delivery status=%d", response.StatusCode)
	}
	var result struct {
		Email       string    `json:"email"`
		ChallengeID string    `json:"challenge_id"`
		Code        string    `json:"code"`
		ExpiresAt   time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.ChallengeID != newest.ChallengeID || result.Code != newest.Code() || result.Email != newest.Email || !result.ExpiresAt.Equal(newest.ExpiresAt) {
		t.Fatal("private endpoint did not return only the latest delivered code")
	}
	if len(response.Cookies()) != 0 {
		t.Fatal("mailbox endpoint issued an authentication cookie")
	}
	response, _ = get(t, server.Client(), server.URL+"/_local/email-code?email=other%40example.test")
	if response.StatusCode != 404 {
		t.Fatal("another recipient received a delivery")
	}
	clock.Store(newest.ExpiresAt.UnixNano())
	response, _ = get(t, server.Client(), server.URL+"/_local/email-code?email=recipient%40example.test")
	if response.StatusCode != 404 {
		t.Fatal("expired delivery remained accessible")
	}
	response, _ = get(t, server.Client(), server.URL+"/api/v1/session")
	if response.StatusCode != 404 {
		t.Fatal("private listener registered application routes")
	}
}

func TestHandlerCannotBeMountedOnPublicOrProxyListener(t *testing.T) {
	mailbox := localmail.New(time.Now)
	endpoint, err := localtestserver.Open(t.Context(), localtestserver.Options{Enabled: true, Address: "127.0.0.1:0", Mailbox: mailbox})
	if err != nil {
		t.Fatal(err)
	}
	defer endpoint.Listener.Close()
	public := httptest.NewServer(endpoint.Handler)
	defer public.Close()
	req, err := http.NewRequestWithContext(t.Context(), "GET", public.URL+"/_local/email-code?email=recipient%40example.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = endpoint.Listener.Addr().String()
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("X-Forwarded-Host", endpoint.Listener.Addr().String())
	response, err := public.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Fatal("mailbox handler accepted a request from a different listener")
	}
	// Direct invocation without the private socket's LocalAddrContextKey also
	// fails closed, even if a caller forges all request headers and RemoteAddr.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "http://local/_local/email-code?email=recipient@example.test", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	endpoint.Handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("mailbox handler accepted an unbound request")
	}
}
