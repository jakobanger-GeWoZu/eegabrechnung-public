// Package econtrol bindet den E-Control-Tarifkalkulator (Schnittstelle „rc/1.0“) an.
//
// Anmeldung: HTTP Basic bei jedem Aufruf, zustandslos. Alle Geldwerte der
// Rate-Antworten in Cent je Jahr (Netz und Abgaben netto, totalGrossSum brutto).
// Testumgebung https://api-dev.e-control.at/rc/1.0, Live https://api.e-control.at/rc/1.0
// — Live erst nach Abnahme durch E-Control und nie zum Entwickeln (Nutzungsbedingungen
// 3.3.7). Grenzen laut Nutzungsbedingungen: 30 gleichzeitige Zugriffe für alle
// Nutzer, 2.500 Zugriffe je Stunde. Deshalb werden die Werte je EEG gespeichert
// (kostenvergleich_tarife) und nur auf Knopfdruck neu geholt.
//
// Konfiguration: je Organisation in den Einstellungen (kostenvergleich_econtrol_zugang),
// sonst ECONTROL_RC_URL, ECONTROL_RC_USER, ECONTROL_RC_PASSWORD aus der Umgebung.
package econtrol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Client struct {
	base, user, pass string
	http             *http.Client
	// Zaehler wird bei jedem Aufruf aufgerufen (für die Meldung der Zugriffszahlen).
	Zaehler func(ctx context.Context)
}

// Adressen der Schnittstelle.
const (
	URLTest      = "https://api-dev.e-control.at/rc/1.0"
	URLProduktiv = "https://api.e-control.at/rc/1.0"
)

// Config sind die Zugangsdaten einer Installation bzw. Organisation.
type Config struct {
	Base, User, Pass string
}

// ConfigFromEnv liest ECONTROL_RC_URL/_USER/_PASSWORD. ok=false ohne vollständige
// Angaben oder ohne https.
func ConfigFromEnv() (Config, bool) {
	c := Config{
		Base: strings.TrimRight(strings.TrimSpace(os.Getenv("ECONTROL_RC_URL")), "/"),
		User: strings.TrimSpace(os.Getenv("ECONTROL_RC_USER")),
		Pass: os.Getenv("ECONTROL_RC_PASSWORD"),
	}
	if c.Base == "" || c.User == "" || c.Pass == "" || !strings.HasPrefix(c.Base, "https://") {
		return Config{}, false
	}
	return c, true
}

// NewFromConfig: Client mit 20 s Zeitlimit je Aufruf.
func NewFromConfig(c Config) *Client {
	return New(c.Base, c.User, c.Pass, &http.Client{Timeout: 20 * time.Second})
}

// NewFromEnv liest die Zugangsdaten aus der Umgebung. Ohne vollständige Angaben: nil.
func NewFromEnv() *Client {
	c, ok := ConfigFromEnv()
	if !ok {
		return nil
	}
	return NewFromConfig(c)
}

func New(base, user, pass string, hc *http.Client) *Client {
	return &Client{base: strings.TrimRight(base, "/"), user: user, pass: pass, http: hc}
}

func (c *Client) Konfiguriert() bool { return c != nil }

// Testumgebung: true, solange gegen api-dev gearbeitet wird.
func (c *Client) Testumgebung() bool { return c != nil && strings.Contains(c.base, "api-dev.") }

// APIError ist eine Fehlerantwort der Schnittstelle.
type APIError struct {
	Status      int
	Code        string
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("e-control %d %s: %s", e.Status, e.Code, e.Description)
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Zaehler != nil {
		c.Zaehler(ctx)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("e-control: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("e-control: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			ErrCode        string `json:"errCode"`
			ErrDescription string `json:"errDescription"`
			Payload        string `json:"payload"`
		}
		_ = json.Unmarshal(data, &e)
		d := e.ErrDescription
		if e.Payload != "" {
			d += " " + e.Payload
		}
		if resp.StatusCode == http.StatusUnauthorized {
			d = "Anmeldung abgelehnt (Benutzer/Passwort prüfen)"
		}
		return &APIError{Status: resp.StatusCode, Code: e.ErrCode, Description: strings.TrimSpace(d)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("e-control: antwort nicht lesbar: %w", err)
	}
	return nil
}

// GridOperator: Netzbetreiber für eine Postleitzahl.
type GridOperator struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	GridAreaID int64  `json:"gridAreaId"`
	BrandHome  int64  `json:"brandHome"`
	ZipCode    string `json:"zipCode"`
}

func (c *Client) GridOperators(ctx context.Context, plz int) ([]GridOperator, error) {
	var out []GridOperator
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/grid-operators?zipCode=%d&energyType=POWER", plz), nil, &out)
	return out, err
}

type CalculatedFee struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type GridCosts struct {
	GridBaseRate    *float64        `json:"gridBaseRate"`
	GridUsageRate   *float64        `json:"gridUsageRate"`
	GridLossRate    *float64        `json:"gridLossRate"`
	MeterRateNetSum *float64        `json:"meterRateNetSum"`
	GridCostsNetSum *float64        `json:"gridCostsNetSum"`
	CalculatedFees  []CalculatedFee `json:"calculatedFees"`
	TotalNetSum     *float64        `json:"totalNetSum"`
	TaxRate         *float64        `json:"taxRate"`
	TotalGrossSum   *float64        `json:"totalGrossSum"`
}

type EnergyCosts struct {
	EnergyRateTotal float64 `json:"energyRateTotal"`
	BaseRate        float64 `json:"baseRate"`
	TotalNetSum     float64 `json:"totalNetSum"`
	TaxRate         float64 `json:"taxRate"`
	TotalGrossSum   float64 `json:"totalGrossSum"`
	ComplexPrice    *string `json:"complexPrice"`
}

type RatedProduct struct {
	ID              int64       `json:"id"`
	AssociationID   int64       `json:"associationId"`
	ProductType     string      `json:"productType"`
	ProductName     string      `json:"productName"`
	BrandID         int64       `json:"brandId"`
	BrandName       string      `json:"brandName"`
	SupplierName    string      `json:"supplierName"`
	AnnualGrossRate float64     `json:"annualGrossRate"`
	RateZoningType  string      `json:"rateZoningType"`
	Energy          EnergyCosts `json:"calculatedProductEnergyCosts"`
	Grid            GridCosts   `json:"calculatedGridCosts"`
	ChangeLink      *struct {
		Link string `json:"link"`
	} `json:"changeLink"`
}

type ProductsRating struct {
	GridOperatorName string         `json:"gridOperatorName"`
	RatedProducts    []RatedProduct `json:"ratedProducts"`
}

type rateRequest struct {
	CustomerGroup             string         `json:"customerGroup"`
	EnergyType                string         `json:"energyType"`
	ZipCode                   int            `json:"zipCode"`
	GridOperatorID            int64          `json:"gridOperatorId"`
	GridAreaID                int64          `json:"gridAreaId"`
	MoveHome                  bool           `json:"moveHome"`
	IncludeSwitchingDiscounts bool           `json:"includeSwitchingDiscounts"`
	FirstMeterOptions         map[string]any `json:"firstMeterOptions,omitempty"`
	FeedInRequestOptions      map[string]any `json:"feedInRequestOptions,omitempty"`
	Membership                *int64         `json:"membership"`
	Requirements              []int64        `json:"requirements"`
	PriceView                 string         `json:"priceView"`
	ReferencePeriod           string         `json:"referencePeriod"`
	IncludeFeedInOptions      bool           `json:"includeFeedInOptions"`
	RcSearchMode              string         `json:"rcSearchMode"`
	ComparisonOptions         map[string]any `json:"comparisonOptions"`
}

func (c *Client) baseRequest(plz int, g GridOperator) rateRequest {
	return rateRequest{
		CustomerGroup: "HOME", EnergyType: "POWER", ZipCode: plz, GridOperatorID: g.ID, GridAreaID: g.GridAreaID,
		Requirements: []int64{}, PriceView: "EUR_PER_YEAR", ReferencePeriod: "ONE_YEAR", RcSearchMode: "STANDARD",
		ComparisonOptions: map[string]any{"brandId": g.BrandHome},
	}
}

// RateBezug: Tarifvergleich Haushalt für einen Jahresverbrauch (kWh).
func (c *Client) RateBezug(ctx context.Context, plz int, g GridOperator, kwh float64) (*ProductsRating, error) {
	req := c.baseRequest(plz, g)
	req.FirstMeterOptions = map[string]any{"standardConsumption": kwh}
	var out ProductsRating
	if err := c.do(ctx, http.MethodPost, "/products/power/rate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RateEinspeisung: Einspeiseprodukte für eine Jahresmenge (kWh) und Leistung (kWp).
// Bezug und Einspeisung lassen sich nicht mehr in einer Abfrage kombinieren.
func (c *Client) RateEinspeisung(ctx context.Context, plz int, g GridOperator, kwh, kwp float64) (*ProductsRating, error) {
	req := c.baseRequest(plz, g)
	req.IncludeFeedInOptions = true
	req.FeedInRequestOptions = map[string]any{"feedIn": kwh, "nominalPower": kwp}
	var out ProductsRating
	if err := c.do(ctx, http.MethodPost, "/products/power/rate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
