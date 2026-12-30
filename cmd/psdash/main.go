package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/pocketsmith"
	"github.com/notbaab/psdash/internal/poller"
	"github.com/notbaab/psdash/internal/server"
	"github.com/notbaab/psdash/internal/store"
)

func main() {
	configPath := flag.String("config", "./config.yaml", "path to config file")
	dev := flag.Bool("dev", false, "serve templates and assets from disk for local development")
	allowAnyInterface := flag.Bool("allow-any-interface", false, "allow binding to all interfaces")
	probe := flag.String("probe", "", "probe a PocketSmith endpoint: me, accounts, budget, budget_summary, transactions")
	account := flag.Int64("account", 0, "account id, required for -probe transactions")
	prune := flag.Bool("prune", false, "prune render-cache tables per the retention window and exit")
	statements := flag.Bool("statements", false, "print credit card statement estimates from the last poll and exit")
	flag.Parse()

	cfg, err := config.Load(*configPath, *allowAnyInterface)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer st.Close()

	client := pocketsmith.New(cfg.Key)

	if *probe != "" {
		if err := runProbe(client, *probe, *account); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if *statements {
		if err := printStatements(context.Background(), os.Stdout, st, cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if *prune {
		n, err := st.Prune(context.Background(), cfg.Retention.BudgetCacheDays)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("pruned %d rows\n", n)
		return
	}

	slog.Info("starting psdash", "config", *configPath, "db", cfg.DBPath, "refresh", cfg.RefreshInterval)

	p := poller.New(cfg, client, st)
	srv, err := server.New(cfg, st, p, *dev)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	slog.Info("listening at http://" + cfg.Listen)

	go p.Run(ctx)

	httpServer := &http.Server{Handler: srv.Routes()}
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("serve", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown", "err", err)
	}
}

func runProbe(client *pocketsmith.Client, probe string, accountID int64) error {
	ctx := context.Background()

	var path string
	var query url.Values

	switch probe {
	case "me":
		path = "/me"
	case "accounts":
		userID, err := probeUserID(ctx, client)
		if err != nil {
			return err
		}
		path = fmt.Sprintf("/users/%d/accounts", userID)
	case "budget":
		userID, err := probeUserID(ctx, client)
		if err != nil {
			return err
		}
		path = fmt.Sprintf("/users/%d/budget", userID)
		query = url.Values{"roll_up": {"1"}}
	case "budget_summary":
		userID, err := probeUserID(ctx, client)
		if err != nil {
			return err
		}
		now := time.Now()
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
		end := now.Format("2006-01-02")
		path = fmt.Sprintf("/users/%d/budget_summary", userID)
		query = url.Values{
			"period":     {"months"},
			"interval":   {"1"},
			"start_date": {start},
			"end_date":   {end},
		}
	case "transactions":
		if accountID == 0 {
			return fmt.Errorf("-account is required for -probe transactions")
		}
		now := time.Now()
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
		end := now.Format("2006-01-02")
		path = fmt.Sprintf("/accounts/%d/transactions", accountID)
		query = url.Values{"start_date": {start}, "end_date": {end}}
	default:
		return fmt.Errorf("unknown probe %q", probe)
	}

	body, err := pocketsmith.Probe(ctx, client, path, query)
	if err != nil {
		return err
	}

	var indented bytes.Buffer
	if err := json.Indent(&indented, body, "", "  "); err != nil {
		return err
	}
	fmt.Println(indented.String())
	return nil
}

func probeUserID(ctx context.Context, client *pocketsmith.Client) (int64, error) {
	me, err := client.Me(ctx)
	if err != nil {
		return 0, err
	}
	return me.ID, nil
}
