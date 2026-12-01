package main

import (
	"log/slog"

	"github.com/lutzerb/eegabrechnung/internal/econtrol"
)

// econtrolEnvZugang liest ECONTROL_RC_URL/_USER/_PASSWORD als Ersatz-Zugang für
// Organisationen ohne eigenen Zugang in den Einstellungen. Ohne Angaben nil.
func econtrolEnvZugang() *econtrol.Config {
	c, ok := econtrol.ConfigFromEnv()
	if !ok {
		slog.Info("E-Control-Tarifkalkulator: kein Zugang am Server (Zugang je Organisation in den Einstellungen möglich)")
		return nil
	}
	slog.Info("E-Control-Tarifkalkulator: Zugang am Server eingerichtet", "testumgebung", c.Base == econtrol.URLTest)
	return &c
}
