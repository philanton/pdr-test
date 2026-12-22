package objectstore_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/philanton/pdr-test/internal/objectstore"
)

func TestPathStyleGetStreamsWithoutCloudCredentials(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/synthetic-bank/edition/image.png" {
			t.Error("wrong S3 method or path-style bucket/key")
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("test unexpectedly required credentials")
		}
		w.Header().Set("Content-Length", "6")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("png"))
		w.(http.Flusher).Flush()
		select {
		case <-release:
			_, _ = w.Write([]byte("end"))
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	store, err := objectstore.New(aws.Config{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, HTTPClient: server.Client()}, "synthetic-bank", objectstore.Options{Endpoint: server.URL, UsePathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	object, err := store.Get(ctx, "edition/image.png")
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	defer object.Body.Close()
	first := make([]byte, 3)
	if _, err := io.ReadFull(object.Body, first); err != nil || string(first) != "png" || object.Size != 6 {
		close(release)
		t.Fatal("first image bytes were not streamed")
	}
	close(release)
	rest, err := io.ReadAll(object.Body)
	if err != nil || string(rest) != "end" {
		t.Fatal("stream did not finish")
	}
}

func TestMissingObjectAndContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(404)
		_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>missing</Message></Error>`)
	}))
	defer server.Close()
	store, err := objectstore.New(aws.Config{Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, HTTPClient: server.Client()}, "synthetic", objectstore.Options{Endpoint: server.URL, UsePathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	object, err := store.Get(t.Context(), "missing")
	if !errors.Is(err, objectstore.ErrNotFound) || object.Body != nil {
		t.Fatalf("missing object: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.Get(ctx, "image"); !errors.Is(err, context.Canceled) {
		t.Fatalf("context replaced: %v", err)
	}
}
