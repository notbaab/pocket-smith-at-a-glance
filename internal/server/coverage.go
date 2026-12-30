package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/coverage"
	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/store"
	"github.com/notbaab/psdash/internal/view"
)

func (s *Server) buildCoverage(ctx context.Context) *view.Coverage {
	if s.cfg.Expenses.Account == "" {
		return nil
	}
	c, err := coverage.Load(ctx, s.store, s.cfg, time.Now().In(s.cfg.Location))
	if err != nil {
		slog.Error("expenses coverage", "err", err)
		return &view.Coverage{Account: s.cfg.Expenses.Account, Error: err.Error()}
	}
	return view.BuildCoverage(c)
}

func (s *Server) handleSetStatementAmount(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	card := r.FormValue("card")
	if !slices.ContainsFunc(s.cfg.Cards, func(c config.Card) bool { return c.Name == card }) {
		http.Error(w, "unknown card", http.StatusBadRequest)
		return
	}
	dueOn, err := time.Parse(time.DateOnly, r.FormValue("due_on"))
	if err != nil {
		http.Error(w, "bad due date", http.StatusBadRequest)
		return
	}
	amount, err := parseStatementAmount(r.FormValue("amount"), r.FormValue("currency"))
	if err != nil {
		http.Error(w, "bad statement amount", http.StatusBadRequest)
		return
	}

	key := store.StatementKey{Card: card, DueOn: dueOn.Format(time.DateOnly)}
	if err := s.store.SetStatementAmount(r.Context(), key, amount); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func parseStatementAmount(raw, currency string) (sql.NullInt64, error) {
	cleaned := strings.NewReplacer(",", "", "$", "", " ", "").Replace(raw)
	if cleaned == "" {
		return sql.NullInt64{}, nil
	}
	amount, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return sql.NullInt64{}, err
	}
	if amount < 0 || math.IsNaN(amount) || amount > 1e9 {
		return sql.NullInt64{}, errors.New("amount out of range")
	}
	return sql.NullInt64{Int64: money.FromFloat(amount, currency).Minor, Valid: true}, nil
}
