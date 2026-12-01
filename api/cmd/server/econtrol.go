package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/econtrol"
	"github.com/lutzerb/eegabrechnung/internal/handler"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

// newEControlClient liest ECONTROL_RC_URL/_USER/_PASSWORD. Ohne Angaben nil
// (Kostenvergleich nur mit Referenzwerten von Hand). Jeder Aufruf wird je Monat
// gezählt, für die quartalsweise Meldung an E-Control.
func newEControlClient(pool *pgxpool.Pool) handler.TarifkalkulatorClient {
	c := econtrol.NewFromEnv()
	if c == nil {
		slog.Info("E-Control-Tarifkalkulator nicht eingerichtet (Kostenvergleich nur mit Werten von Hand)")
		return nil
	}
	repo := repository.NewKostenvergleichRepository(pool)
	c.Zaehler = func(ctx context.Context) {
		if err := repo.ZaehleEControlAbruf(context.WithoutCancel(ctx), time.Now().Format("2006-01")); err != nil {
			slog.Warn("e-control abruf zählen", "error", err)
		}
	}
	slog.Info("E-Control-Tarifkalkulator eingerichtet", "testumgebung", c.Testumgebung())
	return c
}
