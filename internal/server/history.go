package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/notbaab/psdash/internal/store"
	"github.com/notbaab/psdash/internal/view"
)

func (s *Server) addHistory(ctx context.Context, snap *store.Snapshot, rows []view.AccountRow) {
	samples, err := s.store.BalanceSamples(ctx, snap.FetchedAt.AddDate(-1, 0, 0))
	if err != nil {
		slog.Error("balance history", "err", err)
		return
	}
	for i := range rows {
		rows[i].History = view.BuildHistory(samples[int64(rows[i].ID)], rows[i].Balance.Currency, s.cfg.Location)
	}
}

func (s *Server) handleAccountHistory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad account id", http.StatusBadRequest)
		return
	}
	snap, err := s.store.LatestSnapshot(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	accounts := view.Build(snap, store.Health{LastOK: true}, s.cfg).Savings
	i := slices.IndexFunc(accounts, func(a view.AccountRow) bool { return int64(a.ID) == id })
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	samples, err := s.store.BalanceSamples(r.Context(), time.Time{})
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	account := accounts[i]
	account.History = view.BuildHistory(samples[id], account.Balance.Currency, s.cfg.Location)
	if account.History == nil {
		http.NotFound(w, r)
		return
	}
	s.render(w, "expanded-card", account)
}

func toJSON(v any) (string, error) {
	encoded, err := json.Marshal(v)
	return string(encoded), err
}
