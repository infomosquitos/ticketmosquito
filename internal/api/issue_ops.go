package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/infomosquitos/ticketmosquito/internal/config"
	"github.com/infomosquitos/ticketmosquito/internal/jira"
	"github.com/infomosquitos/ticketmosquito/internal/scraper"
	"github.com/infomosquitos/ticketmosquito/internal/session"
	"github.com/infomosquitos/ticketmosquito/internal/store"
	"github.com/infomosquitos/ticketmosquito/pkg/logging"
)

// IssueOpsHandler serves compare + refresh for a single issue.
type IssueOpsHandler struct {
	db   store.Store
	sess *session.Store
	scr  *scraper.Scraper
	cfg  *config.Config
	log  logging.Sugar
}

// NewIssueOpsHandler creates issue compare/refresh handlers.
func NewIssueOpsHandler(db store.Store, sess *session.Store, scr *scraper.Scraper, cfg *config.Config, log logging.Sugar) *IssueOpsHandler {
	return &IssueOpsHandler{db: db, sess: sess, scr: scr, cfg: cfg, log: log}
}

// Compare handles GET /api/issues/{key}/compare[?jira_url=...]
// jira_url (any page on the Jira site) picks the session when several sites are captured.
func (h *IssueOpsHandler) Compare(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "issue key is required"})
		return
	}
	encKey := h.cfg.Session.EncryptionKey
	if encKey == "" {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "encryption key not configured"})
		return
	}

	stored, err := h.db.GetIssueByKey(r.Context(), key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		stored = nil
	}

	sess, siteURL, err := h.resolveSession(r.Context(), key, stored, r.URL.Query().Get("jira_url"))
	if err != nil {
		h.log.Warnw("issue compare: no session", "key", key, "error", err)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	client, err := scraper.ClientFromSession(sess, h.log)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	detail, err := client.GetIssue(r.Context(), key)
	if err != nil {
		if jira.IsUnauthorized(err) {
			_ = h.sess.ClearValidationForURL(encKey, siteURL)
		}
		h.log.Warnw("issue compare: live fetch failed", "key", key, "site", siteURL, "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to fetch live issue: " + err.Error()})
		return
	}

	projectKey, _, _ := jira.ParseProjectRef(key)
	out := map[string]any{
		"issue_key":   key,
		"project_key": projectKey,
		"live": map[string]any{
			"updated": formatOptTimePtr(&detail.Updated),
			"summary": detail.Summary,
		},
	}
	if stored != nil {
		out["stored"] = map[string]any{
			"updated":     formatOptTimePtr(stored.JiraUpdated),
			"summary":     stored.Summary,
			"body_format": stored.BodyFormat,
			"updated_at":  stored.UpdatedAt.UTC().Format(time.RFC3339),
		}
	} else {
		out["stored"] = nil
	}
	writeJSON(w, http.StatusOK, out)
}

// Refresh handles POST /api/issues/{key}/refresh with optional body {"jira_url": "..."}.
// jira_url (any page on the Jira site) picks the session when several sites are captured.
func (h *IssueOpsHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "issue key is required"})
		return
	}
	var req struct {
		JiraURL string `json:"jira_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body: " + err.Error()})
		return
	}
	if err := h.scr.CrawlIssueAt(r.Context(), key, req.JiraURL); err != nil {
		h.log.Errorw("issue refresh failed", "key", key, "jira_url", req.JiraURL, "error", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	iss, err := h.db.GetIssueByKey(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"issue_key": key, "message": "refreshed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue_key":   iss.Key,
		"project_key": iss.ProjectKey,
		"summary":     iss.Summary,
		"updated":     formatOptTimePtr(iss.JiraUpdated),
		"body_format": iss.BodyFormat,
	})
}

func (h *IssueOpsHandler) resolveSession(ctx context.Context, issueKey string, stored *store.Issue, jiraURL string) (*session.Session, string, error) {
	encKey := h.cfg.Session.EncryptionKey
	if strings.TrimSpace(jiraURL) != "" {
		if sess, err := h.sess.GetForURL(encKey, jiraURL); err == nil {
			return sess, sess.SiteURL, nil
		}
	}
	ref := issueKey
	projectKey := ""
	if stored != nil {
		projectKey = stored.ProjectKey
	}
	if projectKey == "" {
		projectKey, _, _ = jira.ParseProjectRef(issueKey)
	}
	if projectKey != "" {
		if p, err := h.db.GetProjectByKey(ctx, projectKey); err == nil && p.URL != "" {
			ref = p.URL
		}
	}
	sess, err := h.sess.GetForURL(encKey, ref)
	if err != nil {
		sess, err = h.sess.Load(encKey)
		if err != nil {
			return nil, "", err
		}
	}
	return sess, sess.SiteURL, nil
}

func formatOptTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
