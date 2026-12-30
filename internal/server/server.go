package server

import (
	"database/sql"
	"encoding/json"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/poller"
	"github.com/notbaab/psdash/internal/store"
	"github.com/notbaab/psdash/internal/view"
)

type Server struct {
	cfg     *config.Config
	store   *store.Store
	poller  *poller.Poller
	assets  *Assets
	tmpl    *template.Template
	dev     bool
	version string
}

func New(cfg *config.Config, st *store.Store, p *poller.Poller, dev bool) (*Server, error) {
	assets, err := NewAssets(dev)
	if err != nil {
		return nil, err
	}

	s := &Server{cfg: cfg, store: st, poller: p, assets: assets, dev: dev, version: runningVersion()}

	if !dev {
		tmpl, err := s.parseTemplates()
		if err != nil {
			return nil, err
		}
		s.tmpl = tmpl
	}

	return s, nil
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("POST /refresh", s.handleRefresh)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /accounts/{id}/history", s.handleAccountHistory)
	mux.HandleFunc("POST /accounts/{id}/hide", s.handleHideAccount)
	mux.HandleFunc("POST /accounts/{id}/show", s.handleShowAccount)
	mux.HandleFunc("POST /accounts/{id}/goal", s.handleSetGoal)
	mux.HandleFunc("POST /accounts/{id}/delta-source", s.handleSetDeltaSource)
	mux.HandleFunc("POST /accounts/reorder", s.handleReorderAccounts)
	mux.HandleFunc("POST /cards/statement", s.handleSetStatementAmount)
	mux.Handle("GET /assets/", s.assets.Handler())
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *Server) parseTemplates() (*template.Template, error) {
	funcs := template.FuncMap{
		"asset":     s.assets.Path,
		"json":      toJSON,
		"pct":       pct,
		"shortDate": shortDate,
		"coverageRow": func(row view.CoverageRow, currency string) map[string]any {
			return map[string]any{"Row": row, "Currency": currency}
		},
	}
	if s.dev {
		return template.New("index.html").Funcs(funcs).ParseGlob("internal/server/templates/*.html")
	}
	return template.New("index.html").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
}

type pageData struct {
	Waiting bool
	Page    view.Page
	Version string
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	snap, err := s.store.LatestSnapshot(ctx)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h, err := s.store.Health(ctx)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	data := pageData{Version: s.version}
	if !snap.HasData {
		data.Waiting = true
		if !h.LastOK {
			data.Page.LastError = h.LastError
		}
	} else {
		data.Page = view.Build(snap, h, s.cfg)
		data.Page.Coverage = s.buildCoverage(ctx)
		s.addHistory(ctx, snap, data.Page.Savings)
	}

	s.render(w, "index.html", data)
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	tmpl := s.tmpl
	if s.dev {
		var err error
		if tmpl, err = s.parseTemplates(); err != nil {
			http.Error(w, "template error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("render", "template", name, "err", err)
	}
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	s.poller.Trigger()
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleHideAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad account id", http.StatusBadRequest)
		return
	}
	if err := s.store.SetAccountHidden(r.Context(), id, true); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleShowAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad account id", http.StatusBadRequest)
		return
	}
	if err := s.store.SetAccountHidden(r.Context(), id, false); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleSetGoal(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad account id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	var goal sql.NullInt64
	raw := strings.TrimSpace(r.FormValue("goal"))
	if raw != "" {
		amount, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			http.Error(w, "bad goal amount", http.StatusBadRequest)
			return
		}
		goal = sql.NullInt64{Int64: money.FromFloat(amount, r.FormValue("currency")).Minor, Valid: true}
	}

	if err := s.store.SetAccountGoal(r.Context(), id, goal); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleSetDeltaSource(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad account id", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	source := r.FormValue("source")
	if source != "transactions" && source != "balances" {
		http.Error(w, "bad delta source", http.StatusBadRequest)
		return
	}

	if err := s.store.SetAccountDeltaSource(r.Context(), id, source); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Switching to transaction deltas needs a poll to sync the account's
	// transactions; until one runs the account has no delta to show.
	if source == "transactions" {
		s.poller.Trigger()
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) handleReorderAccounts(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	parts := strings.Split(r.FormValue("order"), ",")
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			http.Error(w, "bad account id in order", http.StatusBadRequest)
			return
		}
		ids = append(ids, id)
	}

	if err := s.store.SetAccountOrder(r.Context(), ids); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type healthResponse struct {
	LastPollAt          string `json:"last_poll_at"`
	AgeSeconds          int64  `json:"age_seconds"`
	OK                  bool   `json:"ok"`
	ConsecutiveFailures int    `json:"consecutive_failures"`
	LastError           string `json:"last_error"`
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	h, err := s.store.Health(r.Context())
	if err != nil {
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(healthResponse{})
		return
	}

	resp := healthResponse{
		OK:                  h.LastOK,
		ConsecutiveFailures: h.ConsecutiveFailures,
		LastError:           h.LastError,
	}
	if h.HasPolls {
		resp.LastPollAt = h.LastPollAt.UTC().Format(time.RFC3339)
		resp.AgeSeconds = int64(time.Since(h.LastPollAt).Seconds())
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

func pct(v float64) string {
	return strconv.Itoa(int(math.Round(v)))
}

func shortDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2 Jan 2006")
}
