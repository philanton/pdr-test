package postgres_test

import (
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/httpapi"
)

type imageObjects struct {
	calls       int
	missing     bool
	wantContext context.Context
	t           *testing.T
	read        func(context.Context, string) (app.Object, error)
	payload     string
}

func (s *imageObjects) Get(ctx context.Context, key string) (app.Object, error) {
	if ctx != s.wantContext {
		s.t.Fatal("image request context replaced")
	}
	if key != "synthetic/pinned" && key != "synthetic/unpinned" {
		s.t.Fatal("HTTP supplied an arbitrary storage key")
	}
	s.calls++
	if s.read != nil {
		if s.missing {
			key += ".missing"
		}
		return s.read(ctx, key)
	}
	if s.missing {
		return app.Object{}, app.ErrObjectNotFound
	}
	return app.Object{Body: io.NopCloser(strings.NewReader("png")), Size: 3}, nil
}

func TestImageAuthorizationThroughPublicHTTPAndPostgreSQL(t *testing.T) {
	for _, kind := range []string{"guest", "account"} {
		t.Run(kind, func(t *testing.T) {
			d := seeded(t)
			credential := ""
			accountID := ""
			if kind == "account" {
				credential = "account-cookie"
				accountID = id()
				d.session(t, credential, accountID)
			}
			exam := d.start(t, credential)
			if credential == "" {
				credential = exam.Credential
			}
			pinned := exam.Exam.Slots[0].Question.ID
			ticket := map[string]bool{}
			for _, slot := range exam.Exam.Slots {
				ticket[slot.Question.ID] = true
			}
			unpinned := ""
			for _, question := range d.questions {
				if !ticket[question] {
					unpinned = question
					break
				}
			}
			pinnedID, unpinnedID := id(), id()
			if _, err := d.pool.Exec(d.ctx, `INSERT INTO question_images VALUES ($1,$2,3,'synthetic/pinned','image/png',$3,NULL),($4,$5,3,'synthetic/unpinned','image/png',$3,NULL)`, pinnedID, pinned, make([]byte, 32), unpinnedID, unpinned); err != nil {
				t.Fatal(err)
			}
			authentication, err := auth.NewService(make([]byte, 32))
			if err != nil {
				t.Fatal(err)
			}
			objects := &imageObjects{t: t, payload: "png"}
			configureMinIO(t, objects)
			images := app.NewImages(d.store, authentication, objects)
			h, err := httpapi.New("https://app.example.test", httpapi.Services{Sessions: d.service, Exams: d.service, Practice: d.service, Auth: d.service, Images: images, ReportError: func(context.Context, error) { t.Error("unexpected HTTP image error") }})
			if err != nil {
				t.Fatal(err)
			}
			get := func(imageID, cookie string, want int) {
				t.Helper()
				r := httptest.NewRequest("GET", "https://app.example.test/api/v1/images/"+imageID, nil).WithContext(d.ctx)
				objects.wantContext = r.Context()
				if cookie != "" {
					r.AddCookie(&http.Cookie{Name: "__Host-pdr_session", Value: cookie})
				}
				w := httptest.NewRecorder()
				before := objects.calls
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("image status=%d want=%d body=%s", w.Code, want, w.Body.String())
				}
				if w.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatal("image authorization was shared-cacheable")
				}
				if want == 200 && w.Body.String() != objects.payload {
					t.Fatal("image bytes changed")
				}
				if want == 404 && !objects.missing && objects.calls != before {
					t.Fatal("unauthorized image reached object storage")
				}
			}
			get(pinnedID, "", 200)
			get(unpinnedID, "invalid-cookie", 200)
			if _, err := d.pool.Exec(d.ctx, `UPDATE question_bank_versions SET is_active=false WHERE id=$1`, d.bank); err != nil {
				t.Fatal(err)
			}
			get(pinnedID, "", 404)
			get(pinnedID, "invalid-cookie", 404)
			get(unpinnedID, credential, 404)
			get(pinnedID, credential, 200)
			get(id(), credential, 404)
			d.session(t, "unrelated", id())
			get(pinnedID, "unrelated", 404)
			if kind == "account" {
				d.session(t, "same-account", accountID)
				get(pinnedID, "same-account", 200)
			}
			objects.missing = true
			get(pinnedID, credential, 404)
			objects.missing = false
			digest := sha256.Sum256([]byte(credential))
			if _, err := d.pool.Exec(d.ctx, `UPDATE sessions SET created_at=clock_timestamp()-interval '2 days',expires_at=clock_timestamp()-interval '1 second' WHERE token_digest=$1`, digest[:]); err != nil {
				t.Fatal(err)
			}
			get(pinnedID, credential, 404)
			if _, err := d.pool.Exec(d.ctx, `UPDATE sessions SET expires_at=clock_timestamp()+interval '1 day' WHERE token_digest=$1`, digest[:]); err != nil {
				t.Fatal(err)
			}
			get(pinnedID, credential, 200)
			if err := d.service.Logout(d.ctx, credential); err != nil {
				t.Fatal(err)
			}
			get(pinnedID, credential, 404)
		})
	}
}
