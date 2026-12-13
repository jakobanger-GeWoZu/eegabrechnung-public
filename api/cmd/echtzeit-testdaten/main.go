// echtzeit-testdaten legt eine erfundene Test-Gemeinschaft mit Viertelstundenwerten
// an, die zum echten Wetter der letzten Monate passen, und schaltet die Funktion
// „Echtzeit“ für sie ein. Nur für Testumgebungen: Das Programm schreibt ausschließlich
// in die EEG mit dem Namen „Echtzeit-Test“, die es selbst anlegt.
//
//	docker compose exec eegabrechnung-api ./echtzeit-testdaten
//	docker compose exec eegabrechnung-api ./echtzeit-testdaten -tage 200 -ort Linz
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"math/rand"
	"os"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/lutzerb/eegabrechnung/internal/db"
	"github.com/lutzerb/eegabrechnung/internal/echtzeit"
)

const (
	eegName  = "Echtzeit-Test"
	passwort = "echtzeit-test"
)

type anlage struct {
	nr, name string
	kwp      float64 // > 0: Einspeiser mit PV
	verbr    float64 // Grundgröße des Verbrauchs in kW
	waermep  bool
}

var mitglieder = []anlage{
	{"E01", "Sonnenhof Maier", 80, 0.6, false},
	{"E02", "Familie Huber (PV)", 25, 0.4, true},
	{"E03", "Tischlerei Gruber", 50, 1.5, false},
	{"V01", "Familie Bauer", 0, 0.45, true},
	{"V02", "Familie Steiner", 0, 0.35, false},
	{"V03", "Familie Wagner", 0, 0.5, true},
	{"V04", "Gasthaus Pichler", 0, 1.2, false},
	{"V05", "Familie Moser", 0, 0.3, false},
	{"V06", "Familie Hofer", 0, 0.4, true},
	{"V07", "Familie Berger", 0, 0.35, false},
	{"V08", "Familie Fuchs", 0, 0.4, false},
}

func fehler(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "Fehler: "+format+"\n", a...)
	os.Exit(1)
}

func main() {
	tage := flag.Int("tage", 150, "so viele Tage Vergangenheit erzeugen (30 bis 400)")
	ort := flag.String("ort", "St. Pölten", "Ort für das Wetter")
	flag.Parse()
	if *tage < 30 || *tage > 400 {
		fehler("-tage muss zwischen 30 und 400 liegen")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		fehler("DATABASE_URL ist nicht gesetzt")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := db.ConnectNoMigrate(ctx, dsn)
	if err != nil {
		fehler("Datenbank: %v", err)
	}
	defer pool.Close()

	om := echtzeit.NeuesOpenMeteo(os.Getenv("ECHTZEIT_WETTER_URL"), os.Getenv("ECHTZEIT_WETTER_ARCHIV_URL"), os.Getenv("ECHTZEIT_WETTER_ORT_URL"))
	lat, lon, err := om.Ort(ctx, *ort)
	if err != nil {
		fehler("Ort nachschlagen: %v", err)
	}
	lat, lon = math.Round(lat*100)/100, math.Round(lon*100)/100
	jetzt := time.Now().UTC()
	von := jetzt.AddDate(0, 0, -*tage).Truncate(24 * time.Hour)
	// Messwerte kommen wie in echt erst am Folgetag: bis gestern Mitternacht (Wien).
	bis := time.Date(jetzt.In(echtzeit.Wien).Year(), jetzt.In(echtzeit.Wien).Month(), jetzt.In(echtzeit.Wien).Day(), 0, 0, 0, 0, echtzeit.Wien).UTC()
	wetter := map[time.Time]echtzeit.Wetter{}
	if archivBis := jetzt.AddDate(0, 0, -6); von.Before(archivBis) {
		ws, err := om.Archiv(ctx, lat, lon, von, archivBis)
		if err != nil {
			fehler("Wetter-Archiv: %v", err)
		}
		for _, w := range ws {
			wetter[w.Zeit] = w
		}
	}
	ws, err := om.Vorhersage(ctx, lat, lon, 14, 1)
	if err != nil {
		fehler("Wetter: %v", err)
	}
	for _, w := range ws {
		wetter[w.Zeit] = w
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		fehler("%v", err)
	}
	defer tx.Rollback(ctx)

	var eegID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM eegs WHERE name = $1`, eegName).Scan(&eegID)
	if err != nil {
		err = tx.QueryRow(ctx, `
			INSERT INTO eegs (organization_id, name, gemeinschaft_id, netzbetreiber, ort, plz)
			SELECT id, $1, 'RC999990', 'AT008100', $2, '' FROM organizations ORDER BY id LIMIT 1
			RETURNING id`, eegName, *ort).Scan(&eegID)
		if err != nil {
			fehler("EEG anlegen: %v", err)
		}
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(passwort), bcrypt.DefaultCost)
	rng := rand.New(rand.NewSource(42))
	zeilen := 0
	for i, a := range mitglieder {
		email := fmt.Sprintf("%s@echtzeit-test.example", a.nr)
		var memberID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO members (eeg_id, mitglieds_nr, name1, email, status)
			VALUES ($1, $2, $3, $4, 'ACTIVE')
			ON CONFLICT (eeg_id, mitglieds_nr) DO UPDATE SET name1 = EXCLUDED.name1
			RETURNING id`, eegID, a.nr, a.name, email).Scan(&memberID)
		if err != nil {
			fehler("Mitglied %s: %v", a.nr, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO member_portal_credentials (email, password_hash) VALUES (LOWER($1), $2)
			ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash`, email, string(hash)); err != nil {
			fehler("Portal-Passwort: %v", err)
		}
		zp := func(richtung string, n int, kwp *float64) uuid.UUID {
			nummer := fmt.Sprintf("AT008100%022d%02d%d", 999, i+1, n)
			var id uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM meter_points WHERE eeg_id = $1 AND zaehlpunkt = $2`, eegID, nummer).Scan(&id)
			if err != nil {
				err = tx.QueryRow(ctx, `
					INSERT INTO meter_points (member_id, eeg_id, zaehlpunkt, energierichtung, registriert_seit, generation_type, pv_kwp)
					VALUES ($1, $2, $3, $4, $5, CASE WHEN $4 = 'GENERATION' THEN 'PV' END, $6) RETURNING id`,
					memberID, eegID, nummer, richtung, von, kwp).Scan(&id)
				if err != nil {
					fehler("Zählpunkt %s: %v", nummer, err)
				}
			}
			return id
		}
		verbrauchID := zp("CONSUMPTION", 1, nil)
		var erzeugungID uuid.UUID
		if a.kwp > 0 {
			erzeugungID = zp("GENERATION", 2, &a.kwp)
		}
		var mp []uuid.UUID
		var ts []time.Time
		var wh []float64
		wolke := 1.0
		for t := von; t.Before(bis); t = t.Add(15 * time.Minute) {
			w, ok := wetter[t.Truncate(time.Hour)]
			if !ok {
				continue
			}
			l := t.In(echtzeit.Wien)
			h := float64(l.Hour()) + float64(l.Minute())/60
			// Tagesgang: Grundlast, Morgen- und Abendspitze; Gewerbe tagsüber.
			gang := 0.5 + 0.9*math.Exp(-math.Pow(h-7.5, 2)/3) + 1.4*math.Exp(-math.Pow(h-19, 2)/5)
			if a.verbr > 1 {
				gang = 0.4
				if l.Weekday() != time.Sunday && h >= 7 && h < 18 {
					gang = 1.6
				}
			}
			heizen := 1.0
			if a.waermep {
				heizen += math.Max(0, 15-w.Temperatur) * 0.12
			}
			verbr := a.verbr * gang * heizen * math.Exp(rng.NormFloat64()*0.25)
			erz := 0.0
			if a.kwp > 0 {
				wolke = 0.9*wolke + 0.1*(1+rng.NormFloat64()*0.3)
				erz = a.kwp * w.Strahlung / 1000 * 0.8 * math.Max(0.6, math.Min(1.2, wolke))
			}
			// Am Zählpunkt kommt nur der Rest an: Eigenverbrauch zuerst.
			bezug := math.Max(0, verbr-erz)
			einsp := math.Max(0, erz-verbr)
			mp, ts, wh = append(mp, verbrauchID), append(ts, t), append(wh, bezug/4)
			if a.kwp > 0 {
				mp, ts, wh = append(mp, erzeugungID), append(ts, t), append(wh, einsp/4)
			}
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO energy_readings (meter_point_id, ts, wh_total, wh_community, wh_self, source, quality)
			SELECT m, t, round(w::numeric, 4), 0, 0, 'xlsx', 'L1'
			  FROM unnest($1::uuid[], $2::timestamptz[], $3::float8[]) AS u(m, t, w)
			ON CONFLICT (meter_point_id, ts) DO NOTHING`, mp, ts, wh)
		if err != nil {
			fehler("Messwerte %s: %v", a.nr, err)
		}
		zeilen += int(tag.RowsAffected())
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO echtzeit_einstellungen (eeg_id, enabled, lat, lon, gemeinschaft)
		VALUES ($1, true, $2, $3, $4)
		ON CONFLICT (eeg_id) DO UPDATE SET enabled = true, lat = EXCLUDED.lat, lon = EXCLUDED.lon, wetter_abruf_am = NULL, berechnet_am = NULL`,
		eegID, lat, lon, "test"+eegID.String()[:6]); err != nil {
		fehler("Einstellungen: %v (läuft die API mit dem neuen Stand?)", err)
	}
	// Damit die Portal-Anmeldung auf dem Testrechner unter http://localhost:3001 klappt.
	if _, err := tx.Exec(ctx, `
		INSERT INTO organization_domains (organization_id, domain)
		SELECT organization_id, 'localhost' FROM eegs
		 WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM organization_domains WHERE domain = 'localhost')`, eegID); err != nil {
		fehler("Portal-Adresse localhost: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		fehler("%v", err)
	}
	fmt.Printf("Fertig. EEG „%s“ (%s), Wetter für %s (%.2f, %.2f).\n", eegName, eegID, *ort, lat, lon)
	fmt.Printf("%d Mitglieder, %d neue Viertelstundenwerte von %s bis %s.\n", len(mitglieder), zeilen, von.Format("02.01.2006"), bis.Add(-time.Minute).In(echtzeit.Wien).Format("02.01.2006"))
	fmt.Printf("Die Prognose wird innerhalb einer Minute berechnet.\n")
	fmt.Printf("Mitgliederportal: Anmeldung mit E-Mail V01@echtzeit-test.example (oder E01…), Passwort %s\n", passwort)
}
