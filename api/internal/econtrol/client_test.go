package econtrol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Simulierte Schnittstelle: prüft Anmeldung und Aufbau der Anfragen.
func mockServer(t *testing.T, seen *[]map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "nutzer" || p != "geheim" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errCode":"AUTH","errDescription":"denied"}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/grid-operators":
			if r.URL.Query().Get("zipCode") != "2700" || r.URL.Query().Get("energyType") != "POWER" {
				t.Errorf("query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"id":7,"name":"Netz NÖ","gridAreaId":3,"brandHome":42,"zipCode":"2700"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/products/power/rate":
			b, _ := io.ReadAll(r.Body)
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("body: %v", err)
			}
			*seen = append(*seen, m)
			_, _ = w.Write([]byte(`{"gridOperatorName":"Netz NÖ","ratedProducts":[{"id":1,"productName":"Optima","brandId":42,
				"calculatedProductEnergyCosts":{"energyRateTotal":30.33,"baseRate":6624,"totalGrossSum":100}}]}`))
		case r.URL.Path == "/kaputt":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errCode":"X1","errDescription":"falsch","payload":"zipCode"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestClientAnfragen(t *testing.T) {
	var seen []map[string]any
	srv := mockServer(t, &seen)
	defer srv.Close()
	c := New(srv.URL+"/", "nutzer", "geheim", srv.Client())
	zaehler := 0
	c.Zaehler = func(context.Context) { zaehler++ }
	ctx := context.Background()

	ops, err := c.GridOperators(ctx, 2700)
	if err != nil || len(ops) != 1 || ops[0].BrandHome != 42 || ops[0].GridAreaID != 3 {
		t.Fatalf("grid operators: %v %+v", err, ops)
	}
	r, err := c.RateBezug(ctx, 2700, ops[0], 3500)
	if err != nil || len(r.RatedProducts) != 1 || r.RatedProducts[0].Energy.EnergyRateTotal != 30.33 {
		t.Fatalf("rate bezug: %v %+v", err, r)
	}
	if _, err := c.RateEinspeisung(ctx, 2700, ops[0], 5000, 5); err != nil {
		t.Fatalf("rate einspeisung: %v", err)
	}
	if zaehler != 3 {
		t.Errorf("zaehler = %d, want 3", zaehler)
	}
	if len(seen) != 2 {
		t.Fatalf("rate calls = %d", len(seen))
	}
	bez, ein := seen[0], seen[1]
	if co, _ := bez["comparisonOptions"].(map[string]any); co["brandId"] != float64(42) {
		t.Errorf("comparisonOptions.brandId fehlt: %v", bez["comparisonOptions"])
	}
	if fm, _ := bez["firstMeterOptions"].(map[string]any); fm["standardConsumption"] != float64(3500) {
		t.Errorf("firstMeterOptions: %v", bez["firstMeterOptions"])
	}
	if _, ok := bez["feedInRequestOptions"]; ok {
		t.Error("Bezug darf keine feedInRequestOptions senden")
	}
	if _, ok := ein["firstMeterOptions"]; ok {
		t.Error("Einspeisung darf keine firstMeterOptions senden")
	}
	if ein["includeFeedInOptions"] != true {
		t.Error("includeFeedInOptions fehlt")
	}
	if fi, _ := ein["feedInRequestOptions"].(map[string]any); fi["feedIn"] != float64(5000) || fi["nominalPower"] != float64(5) {
		t.Errorf("feedInRequestOptions: %v", ein["feedInRequestOptions"])
	}
	if bez["gridOperatorId"] != float64(7) || bez["gridAreaId"] != float64(3) || bez["zipCode"] != float64(2700) {
		t.Errorf("netzbetreiber im body: %v", bez)
	}
}

func TestClientFehler(t *testing.T) {
	var seen []map[string]any
	srv := mockServer(t, &seen)
	defer srv.Close()

	falsch := New(srv.URL, "nutzer", "falsch", srv.Client())
	_, err := falsch.GridOperators(context.Background(), 2700)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusUnauthorized || ae.Description != "Anmeldung abgelehnt (Benutzer/Passwort prüfen)" {
		t.Fatalf("401: %v", err)
	}

	c := New(srv.URL, "nutzer", "geheim", srv.Client())
	var out any
	err = c.do(context.Background(), http.MethodGet, "/kaputt", nil, &out)
	if !errors.As(err, &ae) || ae.Status != 400 || ae.Code != "X1" || ae.Description != "falsch zipCode" {
		t.Fatalf("400: %v", err)
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("ECONTROL_RC_URL", "https://api-dev.e-control.at/rc/1.0/")
	t.Setenv("ECONTROL_RC_USER", " u ")
	t.Setenv("ECONTROL_RC_PASSWORD", "p")
	c, ok := ConfigFromEnv()
	if !ok || c.Base != URLTest || c.User != "u" {
		t.Fatalf("config: %+v %v", c, ok)
	}
	if !NewFromConfig(c).Testumgebung() {
		t.Error("Testumgebung erwartet")
	}
	t.Setenv("ECONTROL_RC_URL", "http://api-dev.e-control.at/rc/1.0")
	if _, ok := ConfigFromEnv(); ok {
		t.Error("http darf nicht akzeptiert werden")
	}
	t.Setenv("ECONTROL_RC_URL", URLProduktiv)
	t.Setenv("ECONTROL_RC_PASSWORD", "")
	if _, ok := ConfigFromEnv(); ok {
		t.Error("ohne Passwort darf es nicht gehen")
	}
	if NewFromConfig(Config{Base: URLProduktiv, User: "u", Pass: "p"}).Testumgebung() {
		t.Error("Produktiv ist keine Testumgebung")
	}
}
