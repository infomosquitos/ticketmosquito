package api_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infomosquitos/ticketmosquito/internal/api"
	"github.com/infomosquitos/ticketmosquito/internal/config"
	"github.com/infomosquitos/ticketmosquito/internal/datastore"
	"github.com/infomosquitos/ticketmosquito/internal/scraper"
	"github.com/infomosquitos/ticketmosquito/internal/session"
	"github.com/infomosquitos/ticketmosquito/internal/storage"
	"github.com/infomosquitos/ticketmosquito/pkg/logging"
	"go.uber.org/zap"
)

func TestIssueRefresh_multipleSessions(t *testing.T) {
	jiraSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/comment"):
			_, _ = w.Write([]byte(`{"startAt":0,"maxResults":100,"total":0,"comments":[]}`))
		case strings.Contains(r.URL.Path, "/issue/DEMO-1"):
			_, _ = w.Write([]byte(`{"id":"10001","key":"DEMO-1","fields":{"summary":"First","updated":"2024-06-01T12:00:00.000+0000","description":null,"attachment":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer jiraSrv.Close()

	dir := t.TempDir()
	const encKey = "0123456789abcdef0123456789abcdef"
	cfg := &config.Config{
		Database: config.DatabaseConfig{Driver: "sqlite", Path: filepath.Join(dir, "t.db")},
		Storage:  config.StorageConfig{BasePath: filepath.Join(dir, "saved")},
		Session:  config.SessionConfig{EncryptionKey: encKey, FilePath: filepath.Join(dir, "session.enc")},
	}
	log := zap.NewNop()
	if err := datastore.MigrateUp(cfg, "", logging.New("test", log)); err != nil {
		t.Fatal(err)
	}
	db, err := datastore.Open(cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	sessStore := session.NewStore(cfg.Session.FilePath, logging.New("test", log))
	for _, site := range []string{jiraSrv.URL, "https://other-jira.example.com"} {
		if err := sessStore.Upsert(&session.Session{
			SiteURL:    site,
			Cookies:    []session.Cookie{{Name: "JSESSIONID", Value: "x"}},
			CapturedAt: time.Now(),
			Flavor:     session.FlavorCloud,
		}, encKey); err != nil {
			t.Fatal(err)
		}
	}
	writer := storage.NewWriter(cfg.Storage.BasePath, logging.New("storage", log))
	scr := scraper.New(db, sessStore, encKey, writer, logging.New("scraper", log))
	h := api.NewIssueOpsHandler(db, sessStore, scr, cfg, logging.New("issueops", log))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/issues/{key}/refresh", h.Refresh)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/issues/DEMO-1/refresh", bytes.NewReader([]byte(body)))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	if rec := post(`{}`); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "multiple sessions") {
		t.Fatalf("no jira_url, unknown project: status %d body %s", rec.Code, rec.Body.String())
	}
	if rec := post(`{"jira_url":"` + jiraSrv.URL + `/browse/DEMO-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("with jira_url: status %d body %s", rec.Code, rec.Body.String())
	}
	// Project is stored now, so an empty body (older extensions) resolves via its URL.
	if rec := post(""); rec.Code != http.StatusOK {
		t.Fatalf("empty body, stored project: status %d body %s", rec.Code, rec.Body.String())
	}
	if rec := post(`{bad`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: status %d", rec.Code)
	}
	if _, err := db.GetIssueByKey(context.Background(), "DEMO-1"); err != nil {
		t.Fatalf("issue not stored: %v", err)
	}
}
