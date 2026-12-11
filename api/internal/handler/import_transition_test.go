package handler

import (
	"testing"
	"time"

	"github.com/lutzerb/eegabrechnung/internal/domain"
)

// eda_transition_date ist ein Kalendertag (als UTC-Mitternacht gelesen). Excel-Werte ab
// Wiener Mitternacht dieses Tages zählen schon zur EDA-Zeit und werden übersprungen.
func TestFilterByTransitionDate_WienerMitternacht(t *testing.T) {
	cutoff := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	readings := []domain.EnergyReading{
		{Ts: time.Date(2026, 2, 28, 23, 45, 0, 0, viennaLoc)}, // letzte Viertelstunde davor
		{Ts: time.Date(2026, 3, 1, 0, 0, 0, 0, viennaLoc)},    // = 28.02. 23:00 UTC, gehört schon zu EDA
		{Ts: time.Date(2026, 3, 1, 0, 30, 0, 0, viennaLoc)},
	}
	kept, skipped := filterByTransitionDate(readings, &cutoff)
	if len(kept) != 1 || skipped != 2 {
		t.Fatalf("kept %d, skipped %d; want 1 and 2", len(kept), skipped)
	}
}
