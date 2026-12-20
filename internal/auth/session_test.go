package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

func TestCreateGuestSessionFixedLifetimeAndExpiryRetainsHistory(t *testing.T) {
	s, f := testService(), newTestStore()
	result, err := s.CreateGuestSession(context.Background(), f, CreateGuestSessionCommand{})
	if err != nil || result.Rejection != "" || result.Session.ID == "" || result.Session.AccountID != "" || result.Credential == "" {
		t.Fatalf("create guest = %+v %v", result, err)
	}
	if !result.Session.ExpiresAt.Equal(testTime.Add(7 * 24 * time.Hour)) {
		t.Fatal("guest credential must expire in exactly seven days")
	}
	credentialBytes, err := base64.RawURLEncoding.DecodeString(result.Credential)
	if err != nil || len(credentialBytes) != 32 {
		t.Fatal("guest credential must be an opaque 32-byte token")
	}
	saved, ok := f.sessions[digest(result.Credential)]
	if !ok || saved.ID != result.Session.ID || saved.AccountID != "" || !saved.CreatedAt.Equal(testTime) || !saved.RevokedAt.IsZero() {
		t.Fatal("guest storage snapshot does not match the new session")
	}
	second, err := s.CreateGuestSession(context.Background(), f, CreateGuestSessionCommand{})
	if err != nil || second.Session.ID == result.Session.ID || second.Credential == result.Credential {
		t.Fatal("guest creation must issue a fresh session and credential")
	}
	for _, at := range []time.Time{result.Session.ExpiresAt.Add(-time.Nanosecond), result.Session.ExpiresAt, result.Session.ExpiresAt.Add(time.Hour)} {
		f.now = at
		resolved, err := s.ResolveSession(context.Background(), f, SessionCommand{Credential: result.Credential})
		if err != nil {
			t.Fatal(err)
		}
		if at.Before(result.Session.ExpiresAt) {
			if resolved.Rejection != "" || resolved.Session != result.Session {
				t.Fatal("live guest credential was rejected")
			}
		} else if resolved.Rejection != RejectedSession || resolved.Session.ID != "" {
			t.Fatal("expired guest credential still grants access")
		}
		if len(f.sessions) != 2 || f.sessions[digest(result.Credential)] != saved {
			t.Fatal("expiry must retain the guest row and history ownership")
		}
	}
}

func TestCreateGuestSessionFailuresAndContext(t *testing.T) {
	for _, operation := range []string{"now", "insert_session"} {
		t.Run(operation, func(t *testing.T) {
			s, f := testService(), newTestStore()
			f.fail = operation
			result, err := s.CreateGuestSession(context.Background(), f, CreateGuestSessionCommand{})
			if !errors.Is(err, errStorage) || result.Credential != "" || len(f.sessions) != 0 {
				t.Fatalf("guest storage failure = %+v %v", result, err)
			}
		})
	}
	s, f := testService(), newTestStore()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), struct{}{}, "guest-request"))
	defer cancel()
	f.wantContext = ctx
	if _, err := s.CreateGuestSession(ctx, f, CreateGuestSessionCommand{}); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, err := s.CreateGuestSession(ctx, f, CreateGuestSessionCommand{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("guest cancellation = %v", err)
	}
	for _, generator := range []func() string{nil, func() string { return "" }} {
		s, f := testService(), newTestStore()
		s.newID = generator
		if _, err := s.CreateGuestSession(context.Background(), f, CreateGuestSessionCommand{}); err == nil || len(f.sessions) != 0 {
			t.Fatal("invalid ID generation must fail without a session write")
		}
	}
}

func TestNewServiceOwnsKeyAndUsesDefaultIDs(t *testing.T) {
	for _, key := range [][]byte{nil, make([]byte, 31)} {
		if _, err := NewService(key); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid key = %v", err)
		}
	}
	key := make([]byte, 32)
	s, err := NewService(key)
	if err != nil {
		t.Fatal(err)
	}
	// Mutating the startup buffer must not change an already constructed service.
	key[0] = 1
	f := newTestStore()
	_, delivery := issue(t, s, f, defaultIssue())
	otherReplica, err := NewService(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	result, err := otherReplica.CompleteEmailSignIn(context.Background(), f, signInCommand(delivery))
	if err != nil || result.Rejection != "" || !result.AccountCreated || result.Session.ID == delivery.ChallengeID || len(result.Session.ID) != 36 || len(result.Session.AccountID) != 36 {
		t.Fatalf("default constructor flow = %+v %v", result, err)
	}
}
