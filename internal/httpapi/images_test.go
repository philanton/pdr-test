package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/philanton/pdr-test/internal/app"
)

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error { b.closed = true; return nil }

type imageFake struct {
	t           *testing.T
	ctx         context.Context
	body        *trackedBody
	err         error
	contentType string
}

func (f imageFake) OpenImage(ctx context.Context, credential, id string) (app.Image, error) {
	if ctx != f.ctx || credential != "opaque" || id != "11111111-1111-4111-8111-111111111111" {
		f.t.Fatal("image context/credential/ID changed")
	}
	return app.Image{Object: app.Object{Body: f.body, Size: 3}, ContentType: f.contentType}, f.err
}

// Test stream cleanup and failure translation independently of catalog reads;
// public-router/real-PostgreSQL tests cover the authorization boundary.
func TestImageTranslationClosesStreamAndHidesObjectErrors(t *testing.T) {
	for _, test := range []struct {
		name, contentType string
		err               error
		status            int
	}{{"png", "image/png", nil, 200}, {"jpeg", "image/jpeg", nil, 200}, {"missing", "image/png", app.ErrObjectNotFound, 404}, {"unsafe-type", "image/svg+xml", nil, 500}, {"storage-error", "image/png", errors.New("private bucket detail"), 500}} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://app/", nil)
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "opaque"})
			body := &trackedBody{Reader: strings.NewReader("png")}
			reports := 0
			h := &handler{services: Services{Images: imageFake{t: t, ctx: r.Context(), body: body, err: test.err, contentType: test.contentType}, ReportError: func(context.Context, error) { reports++ }}}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = r
			c.Params = gin.Params{{Key: "image_id", Value: "11111111-1111-4111-8111-111111111111"}}
			h.image(c)
			if w.Code != test.status {
				t.Fatalf("image status=%d", w.Code)
			}
			if test.err == nil && !body.closed {
				t.Fatal("image body leaked")
			}
			if test.status == 200 && (w.Body.String() != "png" || w.Header().Get("Content-Length") != "3" || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin") {
				t.Fatal("streamed raster response mismatch")
			}
			if strings.Contains(w.Body.String(), "bucket") {
				t.Fatal("storage error leaked")
			}
			if test.status == 500 && reports != 1 {
				t.Fatal("unexpected image error not reported exactly once")
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("broken image stream") }
func TestBrokenImageStreamAbortsAndCloses(t *testing.T) {
	r := httptest.NewRequest("GET", "http://app/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "opaque"})
	body := &trackedBody{Reader: brokenReader{}}
	h := &handler{services: Services{Images: imageFake{t: t, ctx: r.Context(), body: body, contentType: "image/png"}, ReportError: func(context.Context, error) {}}}
	defer func() {
		if recover() != http.ErrAbortHandler || !body.closed {
			t.Fatal("broken image response did not abort/close")
		}
	}()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = r
	c.Params = gin.Params{{Key: "image_id", Value: "11111111-1111-4111-8111-111111111111"}}
	h.image(c)
}
