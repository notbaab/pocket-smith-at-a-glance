package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/notbaab/psdash/internal/config"
	"github.com/notbaab/psdash/internal/money"
	"github.com/notbaab/psdash/internal/statement"
	"github.com/notbaab/psdash/internal/store"
)

const statementDateFormat = "2 Jan"

func printStatements(ctx context.Context, w io.Writer, st *store.Store, cfg *config.Config) error {
	if len(cfg.Cards) == 0 {
		return errors.New("no cards configured; add them under cards: in the config file")
	}
	cards, err := statement.Load(ctx, st, cfg.Cards, time.Now().In(cfg.Location))
	if err != nil {
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	fmt.Fprintln(tw, "CARD\tCLOSED\tDUE\tSTATEMENT\tSTATUS\tSINCE CLOSING\tCORRECTION")
	for _, c := range cards {
		amount, status := c.Current.Estimate, "estimate"
		if c.Current.IsPaid() {
			amount, status = c.Current.Paid, "paid"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", c.Name,
			c.Current.ClosedOn.Format(statementDateFormat), c.Current.DueOn.Format(statementDateFormat),
			money.New(amount, c.Currency), status,
			money.New(c.Accruing, c.Currency), money.New(-c.Correction, c.Currency))
	}

	fmt.Fprintln(tw, "\nPAST STATEMENTS\tCLOSED\tDUE\tESTIMATE\tPAID\tDIFFERENCE")
	for _, c := range cards {
		for _, s := range c.Past {
			paid, difference := "not found", ""
			if s.IsPaid() {
				paid = money.New(s.Paid, c.Currency).String()
				difference = money.New(s.Estimate-s.Paid, c.Currency).String()
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", c.Name,
				s.ClosedOn.Format(statementDateFormat), s.DueOn.Format(statementDateFormat),
				money.New(s.Estimate, c.Currency), paid, difference)
		}
	}
	return tw.Flush()
}
