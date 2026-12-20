package postgres_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/philanton/pdr-test/internal/app"
	"github.com/philanton/pdr-test/internal/auth"
	"github.com/philanton/pdr-test/internal/auth/localmail"
	"github.com/philanton/pdr-test/internal/postgres"
)

var sequence atomic.Uint64

func id() string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", sequence.Add(1)) }

type databaseTest struct {
	ctx                     context.Context
	url                     string
	pool                    *pgxpool.Pool
	store                   *postgres.Store
	service                 *app.Service
	mailbox                 *localmail.Mailbox
	bank, topic, emptyTopic string
	questions               []string
}

// Each test creates/drops its own database. The configured database is only a
// control connection, never truncated or migrated. No containers or stack wiring.
func disposable(t *testing.T, migrate bool) *databaseTest {
	t.Helper()
	base := os.Getenv("PDR_POSTGRES_TEST_URL")
	if base == "" {
		t.Skip("set PDR_POSTGRES_TEST_URL to a disposable PostgreSQL server with CREATEDB permission")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	t.Cleanup(cancel)
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "pdr_test_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+quoted); err != nil {
		_ = admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, `DROP DATABASE `+quoted+` WITH (FORCE)`); err != nil {
			t.Errorf("drop disposable database: %v", err)
		}
		if err := admin.Close(cleanup); err != nil {
			t.Errorf("close control connection: %v", err)
		}
	})
	config, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Database = name
	config.MaxConns = 6
	// ConnString preserves the original text, so update the migration DSN too.
	url := databaseURL(t, base, name)
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if migrate {
		if err := postgres.Migrate(ctx, url); err != nil {
			t.Fatal(err)
		}
	}
	authentication, err := auth.NewService(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	mailbox := localmail.New(time.Now)
	store := postgres.New(pool)
	return &databaseTest{ctx: ctx, url: url, pool: pool, store: store, service: app.New(store, authentication, mailbox), mailbox: mailbox}
}

func databaseURL(t *testing.T, base, name string) string {
	t.Helper()
	// Both URI and keyword DSNs are accepted by pgx. An appended database
	// parameter overrides the original for keyword DSNs.
	if !strings.HasPrefix(base, "postgres://") && !strings.HasPrefix(base, "postgresql://") {
		return base + " dbname=" + name
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	q := u.Query()
	q.Del("dbname")
	q.Del("database")
	u.RawQuery = q.Encode()
	return u.String()
}

func seeded(t *testing.T) *databaseTest {
	t.Helper()
	d := disposable(t, true)
	d.bank, d.topic, d.emptyTopic = id(), id(), id()
	tx, err := d.pool.Begin(d.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(d.ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(d.ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO question_bank_versions VALUES ($1,'2026-01-01','synthetic',clock_timestamp(),true)`, d.bank)
	exec(`INSERT INTO question_topics VALUES ($1,$2,1,NULL,'Synthetic'),($3,$2,2,NULL,'Empty')`, d.topic, d.bank, d.emptyTopic)
	for i := 1; i <= 25; i++ {
		question := id()
		d.questions = append(d.questions, question)
		exec(`INSERT INTO questions VALUES ($1,$2,$3,'Synthetic question')`, question, d.topic, i)
		exec(`INSERT INTO question_answer_options VALUES ($1,1,'First'),($1,2,'Second')`, question)
		exec(`INSERT INTO question_solutions VALUES ($1,2)`, question)
	}
	exec(`INSERT INTO question_images VALUES ($1,$2,1,'synthetic/image-1','image/png',$3,NULL),($4,$2,2,'synthetic/image-2','image/png',$3,'Reviewed synthetic image')`, id(), d.questions[0], make([]byte, 32), id())
	if err := tx.Commit(d.ctx); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *databaseTest) session(t *testing.T, credential, accountID string) string {
	t.Helper()
	sessionID := id()
	if accountID != "" {
		if _, err := d.pool.Exec(d.ctx, `INSERT INTO accounts VALUES ($1,clock_timestamp()) ON CONFLICT DO NOTHING`, accountID); err != nil {
			t.Fatal(err)
		}
	}
	digest := sha256.Sum256([]byte(credential))
	if _, err := d.pool.Exec(d.ctx, `INSERT INTO sessions (id,account_id,token_digest,created_at,expires_at) VALUES ($1,$2,$3,clock_timestamp(),clock_timestamp()+interval '30 days')`, sessionID, nullable(accountID), digest[:]); err != nil {
		t.Fatal(err)
	}
	return sessionID
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func (d *databaseTest) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var count int
	if err := d.pool.QueryRow(d.ctx, query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func (d *databaseTest) start(t *testing.T, credential string) app.StartExamResult {
	t.Helper()
	result, err := d.service.StartExam(d.ctx, credential)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func (d *databaseTest) issue(t *testing.T, credential, browser, email string) auth.CompleteEmailCommand {
	t.Helper()
	result, err := d.service.IssueEmailCode(d.ctx, auth.IssueEmailCodeCommand{Email: email, BrowserBinding: browser, Intent: auth.SignIn, SessionCredential: credential})
	if err != nil || result.Rejection != "" {
		t.Fatalf("issue challenge: rejection=%s err=%v", result.Rejection, err)
	}
	delivery, err := d.mailbox.Latest(d.ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	return auth.CompleteEmailCommand{ChallengeID: result.ChallengeID, Code: delivery.Code(), BrowserBinding: browser, SessionCredential: credential}
}
