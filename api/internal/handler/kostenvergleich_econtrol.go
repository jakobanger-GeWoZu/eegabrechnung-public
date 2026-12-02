package handler

// Referenzwerte für den Kostenvergleich aus dem E-Control-Tarifkalkulator holen:
// Netzentgelte, Steuern und Abgaben des Netzgebiets, Produkte des örtlichen
// Landesversorgers (GridOperator.brandHome) für Bezug und Einspeisung.
//
// Die Schnittstelle kennt kein „Standardprodukt“; als Richtwert schlagen wir das
// günstigste berechenbare Bezugsprodukt bzw. die höchste Einspeisevergütung der Marke
// des örtlichen Versorgers vor, die Verwaltung kann ein anderes wählen.
//
// Netz- und Abgabenwerte liefert die Schnittstelle nur als Jahressumme für einen
// Verbrauch. Zwei Abfragen (3.500 und 2.000 kWh) trennen Arbeits- und Fixanteile.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lutzerb/eegabrechnung/internal/econtrol"
	"github.com/lutzerb/eegabrechnung/internal/kostenvergleich"
	"github.com/lutzerb/eegabrechnung/internal/repository"
)

const (
	kvVerbrauch1   = 3500.0
	kvVerbrauch2   = 2000.0
	kvEinspeiseKwh = 3000.0
	kvEinspeiseKwp = 5.0
)

type kvEControlVorschau struct {
	PLZ                  string                  `json:"plz"`
	Netzbetreiber        []econtrol.GridOperator `json:"netzbetreiber"`
	Gewaehlt             econtrol.GridOperator   `json:"gewaehlt"`
	NetzAbgaben          econtrol.NetzAbgaben    `json:"netz_abgaben"`
	BezugProdukte        []econtrol.Produkt      `json:"bezug_produkte"`
	EinspeiseProdukte    []econtrol.Produkt      `json:"einspeise_produkte"`
	VorschlagBezug       int64                   `json:"vorschlag_bezug_id"`
	VorschlagEinspeisung int64                   `json:"vorschlag_einspeisung_id"`
	Markt                econtrol.Marktspanne    `json:"markt"`
	MarktEinspMaxCtKwh   float64                 `json:"markt_einspeise_max_ct_kwh"`
	MarktEinspAvgCtKwh   float64                 `json:"markt_einspeise_avg_ct_kwh"`
	Testumgebung         bool                    `json:"testumgebung"`
	AbgerufenAm          time.Time               `json:"abgerufen_am"`
}

func econtrolVorschau(ctx context.Context, ec TarifkalkulatorClient, plzStr string, gridOperatorID int64) (kvEControlVorschau, int, error) {
	plzStr = strings.TrimSpace(plzStr)
	plz, err := strconv.Atoi(plzStr)
	if err != nil || len(plzStr) != 4 {
		return kvEControlVorschau{}, http.StatusBadRequest, errors.New("PLZ muss vierstellig sein")
	}
	ops, err := ec.GridOperators(ctx, plz)
	if err != nil {
		return kvEControlVorschau{}, http.StatusBadGateway, err
	}
	if len(ops) == 0 {
		return kvEControlVorschau{}, http.StatusNotFound, errors.New("kein Netzbetreiber für diese PLZ")
	}
	g := ops[0]
	for _, o := range ops {
		if o.ID == gridOperatorID {
			g = o
		}
	}
	r1, err := ec.RateBezug(ctx, plz, g, kvVerbrauch1)
	if err != nil {
		return kvEControlVorschau{}, http.StatusBadGateway, err
	}
	r2, err := ec.RateBezug(ctx, plz, g, kvVerbrauch2)
	if err != nil {
		return kvEControlVorschau{}, http.StatusBadGateway, err
	}
	na, err := econtrol.LeiteNetzAbgabenAb(r1, kvVerbrauch1, r2, kvVerbrauch2)
	if err != nil {
		return kvEControlVorschau{}, http.StatusBadGateway, err
	}
	v := kvEControlVorschau{PLZ: plzStr, Netzbetreiber: ops, Gewaehlt: g, NetzAbgaben: na,
		BezugProdukte: econtrol.BezugsProdukte(r1, kvVerbrauch1, r2, kvVerbrauch2, g.BrandHome),
		Markt:         econtrol.MarktspanneBezug(econtrol.BezugsProdukte(r1, kvVerbrauch1, r2, kvVerbrauch2, 0)),
		Testumgebung:  ec.Testumgebung(), AbgerufenAm: time.Now().UTC()}
	rf, err := ec.RateEinspeisung(ctx, plz, g, kvEinspeiseKwh, kvEinspeiseKwp)
	if err != nil {
		slog.Warn("kostenvergleich: e-control einspeisung", "error", err)
		v.EinspeiseProdukte = []econtrol.Produkt{}
	} else {
		v.EinspeiseProdukte = econtrol.EinspeiseProdukte(rf, kvEinspeiseKwh, g.BrandHome)
		v.MarktEinspMaxCtKwh, v.MarktEinspAvgCtKwh = econtrol.MarktspanneEinspeisung(econtrol.EinspeiseProdukte(rf, kvEinspeiseKwh, 0))
	}
	if len(v.BezugProdukte) > 0 {
		v.VorschlagBezug = v.BezugProdukte[0].ID
	}
	if len(v.EinspeiseProdukte) > 0 {
		v.VorschlagEinspeisung = v.EinspeiseProdukte[0].ID
	}
	return v, http.StatusOK, nil
}

func ecFehler(w http.ResponseWriter, status int, err error) {
	var ae *econtrol.APIError
	if errors.As(err, &ae) {
		slog.Warn("kostenvergleich: e-control", "status", ae.Status, "code", ae.Code, "error", ae.Description)
		jsonError(w, "E-Control: "+ae.Description, http.StatusBadGateway)
		return
	}
	if status == http.StatusBadGateway {
		slog.Warn("kostenvergleich: e-control", "error", err)
		jsonError(w, "E-Control nicht erreichbar", http.StatusBadGateway)
		return
	}
	jsonError(w, err.Error(), status)
}

// GetEControl: GET /eegs/{eegID}/kostenvergleich/econtrol?plz=&grid_operator_id= — Vorschau.
func (h *KostenvergleichHandler) GetEControl(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	ec, ok := h.ecBereit(w, r.Context(), eeg.OrganizationID)
	if !ok {
		return
	}
	gid, _ := strconv.ParseInt(r.URL.Query().Get("grid_operator_id"), 10, 64)
	v, status, err := econtrolVorschau(r.Context(), ec, r.URL.Query().Get("plz"), gid)
	if err != nil {
		ecFehler(w, status, err)
		return
	}
	writeKV(w, v)
}

// PostEControl: POST /eegs/{eegID}/kostenvergleich/econtrol — holt die Werte neu und
// speichert sie als Referenzwerte (quelle econtrol).
// Body {plz, grid_operator_id, gueltig_ab, netzbetreiber, bezug_produkt_id, einspeise_produkt_id}.
func (h *KostenvergleichHandler) PostEControl(w http.ResponseWriter, r *http.Request) {
	_, eeg, ok := requireAdminEEGAccess(w, r, h.eegRepo)
	if !ok {
		return
	}
	ec, ok := h.ecBereit(w, r.Context(), eeg.OrganizationID)
	if !ok {
		return
	}
	var body struct {
		PLZ                string `json:"plz"`
		GridOperatorID     int64  `json:"grid_operator_id"`
		GueltigAb          string `json:"gueltig_ab"`
		Netzbetreiber      string `json:"netzbetreiber"`
		BezugProduktID     int64  `json:"bezug_produkt_id"`
		EinspeiseProduktID int64  `json:"einspeise_produkt_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		jsonError(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if _, err := time.Parse("2006-01-02", body.GueltigAb); err != nil {
		jsonError(w, "gueltig_ab muss YYYY-MM-DD sein", http.StatusBadRequest)
		return
	}
	nb, ok := normNetzbetreiber(body.Netzbetreiber)
	if !ok {
		jsonError(w, "netzbetreiber: leer oder 8 Zeichen wie AT008100", http.StatusBadRequest)
		return
	}
	v, status, err := econtrolVorschau(r.Context(), ec, body.PLZ, body.GridOperatorID)
	if err != nil {
		ecFehler(w, status, err)
		return
	}
	finde := func(l []econtrol.Produkt, id int64) *econtrol.Produkt {
		for i := range l {
			if l[i].ID == id {
				return &l[i]
			}
		}
		return nil
	}
	bezug := finde(v.BezugProdukte, body.BezugProduktID)
	if bezug == nil && len(v.BezugProdukte) > 0 {
		bezug = &v.BezugProdukte[0]
	}
	einsp := finde(v.EinspeiseProdukte, body.EinspeiseProduktID)
	if einsp == nil && len(v.EinspeiseProdukte) > 0 {
		einsp = &v.EinspeiseProdukte[0]
	}
	na := v.NetzAbgaben
	t := kostenvergleich.Tarif{
		NetzArbeitCtKwh: na.NetzArbeitCtKwh, NetzVerlustCtKwh: na.NetzVerlustCtKwh, NetzFixEurJahr: na.NetzFixEurJahr,
		ElAbgabeCtKwh: na.ElAbgabeCtKwh, FoerderbeitragCtKwh: na.FoerderbeitragCtKwh, FoerderpauschaleEur: na.FoerderpauschaleEur,
		WeitereCtKwh: na.WeitereCtKwh, WeitereEurJahr: na.WeitereEurJahr, UStPct: na.UStPct,
		MarktMinCtKwh: v.Markt.MinCtKwh, MarktMinGrundEur: v.Markt.MinGrundEurJahr,
		MarktAvgCtKwh: v.Markt.AvgCtKwh, MarktAvgGrundEur: v.Markt.AvgGrundEurJahr,
		MarktEinspMaxCtKwh: v.MarktEinspMaxCtKwh, MarktEinspAvgCtKwh: v.MarktEinspAvgCtKwh,
	}
	// Netzwerte und Abgaben aus dem Tarifkalkulator gelten nur als Notbehelf (netz_quelle
	// „econtrol“). Hat die Zeile ab diesem Tag schon Netzwerte aus der Datenquelle oder von
	// Hand, bleiben diese erhalten; der Abruf setzt dann nur Lieferant, Einspeisung und Markt.
	z := repository.KVTarifZeile{EegID: eeg.ID, Netzbetreiber: nb, GueltigAb: body.GueltigAb, Quelle: "econtrol", PLZ: v.PLZ, NetzQuelle: kvNetzQuelleEControl}
	if alle, err := h.repo.ListTarife(r.Context(), eeg.ID); err != nil {
		slog.Error("kostenvergleich: e-control tarife lesen", "error", err)
		jsonError(w, "failed to load", http.StatusInternalServerError)
		return
	} else {
		for _, b := range alle {
			if b.Netzbetreiber == nb && b.Netzbereich == "" && b.Netzebene == 0 && b.Tarifart == "" && b.GueltigAb == body.GueltigAb && netzAutoritativ(b) {
				t.NetzArbeitCtKwh, t.NetzVerlustCtKwh, t.NetzFixEurJahr = b.Tarif.NetzArbeitCtKwh, b.Tarif.NetzVerlustCtKwh, b.Tarif.NetzFixEurJahr
				t.ElAbgabeCtKwh, t.FoerderbeitragCtKwh, t.FoerderpauschaleEur = b.Tarif.ElAbgabeCtKwh, b.Tarif.FoerderbeitragCtKwh, b.Tarif.FoerderpauschaleEur
				t.WeitereCtKwh, t.WeitereEurJahr, t.SonstigeAbgabenPct, t.UStPct = b.Tarif.WeitereCtKwh, b.Tarif.WeitereEurJahr, b.Tarif.SonstigeAbgabenPct, b.Tarif.UStPct
				z.NetzReduktionPct, z.NetzQuelle = b.NetzReduktionPct, b.NetzQuelle
				if z.NetzQuelle == "" {
					z.NetzQuelle = b.Quelle
				}
				break
			}
		}
	}
	if bezug != nil {
		t.LieferantCtKwh, t.LieferantGrundEur = bezug.CtKwh, bezug.GrundEurJahr
		z.LieferantName, z.ProduktName = bezug.Marke, bezug.Name
	}
	if einsp != nil {
		t.EinspeiseCtKwh = einsp.CtKwh
	}
	z.Tarif = t
	now := v.AbgerufenAm
	z.AbgerufenAm = &now
	raw, _ := json.Marshal(map[string]any{"netzbetreiber": v.Gewaehlt, "netz_abgaben": na, "bezug": bezug, "einspeisung": einsp, "markt": v.Markt,
		"markt_einspeise_max_ct_kwh": v.MarktEinspMaxCtKwh, "markt_einspeise_avg_ct_kwh": v.MarktEinspAvgCtKwh, "testumgebung": v.Testumgebung})
	z.Rohdaten = raw
	saved, err := h.repo.UpsertTarif(r.Context(), z)
	if err != nil {
		slog.Error("kostenvergleich: e-control speichern", "error", err)
		jsonError(w, "failed to save", http.StatusInternalServerError)
		return
	}
	jsonOK(w, saved)
}
