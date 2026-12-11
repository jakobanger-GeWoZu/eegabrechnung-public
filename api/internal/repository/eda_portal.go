package repository

// EDA-Portal-Abruf (Migration 20261203190000): Zugang je EEG, Abrufe und gesehene
// Nachrichten. Eigene Abfragen, nicht Teil des EEG-Scans und nicht im Backup.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lutzerb/eegabrechnung/internal/crypto"
	"github.com/lutzerb/eegabrechnung/internal/domain"
)

// ErrEDAPortalAbrufLaeuft: Für diese EEG läuft schon ein Abruf.
var ErrEDAPortalAbrufLaeuft = errors.New("eda portal: run already in progress")

type EDAPortalRepository struct {
	db     *pgxpool.Pool
	encKey []byte
}

func NewEDAPortalRepository(db *pgxpool.Pool, encKey []byte) *EDAPortalRepository {
	return &EDAPortalRepository{db: db, encKey: encKey}
}

// EDAPortalZugang ist der Zugang einer EEG zum EDA-Portal. Passwort nur entschlüsselt
// im Speicher, nie in einer Antwort.
type EDAPortalZugang struct {
	EegID           uuid.UUID
	Aktiv           bool
	Email           string
	Passwort        string
	PasswortGesetzt bool
	// PasswortUnlesbar: Es ist ein Passwort gespeichert, es lässt sich aber nicht
	// entschlüsseln (z. B. CREDENTIAL_ENCRYPTION_KEY geändert). Dann gilt es als nicht
	// gesetzt; der Admin muss es neu eingeben.
	PasswortUnlesbar bool
	PortalID         string
	PortalIDManuell  bool
	AutoAbruf        bool
	AktualisiertAm   time.Time
}

// Zugang liest den Zugang; ohne Zeile (nil, nil).
func (r *EDAPortalRepository) Zugang(ctx context.Context, eegID uuid.UUID) (*EDAPortalZugang, error) {
	var z EDAPortalZugang
	var enc string
	err := r.db.QueryRow(ctx, `
		SELECT eeg_id, aktiv, email, passwort_enc, portal_id, portal_id_manuell, auto_abruf, aktualisiert_am
		  FROM eda_portal_zugang WHERE eeg_id = $1`, eegID).
		Scan(&z.EegID, &z.Aktiv, &z.Email, &enc, &z.PortalID, &z.PortalIDManuell, &z.AutoAbruf, &z.AktualisiertAm)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("eda portal zugang: %w", err)
	}
	if enc != "" {
		pw, err := crypto.Decrypt(r.encKey, enc)
		if err != nil {
			// Nicht mit Fehler abbrechen: Die Einstellungen sollen sich trotzdem öffnen
			// lassen, damit das Passwort neu eingegeben werden kann.
			slog.Warn("eda portal zugang: password not decryptable", "eeg_id", eegID, "error", err)
			z.PasswortUnlesbar = true
		} else {
			z.Passwort = pw
			z.PasswortGesetzt = true
		}
	}
	return &z, nil
}

// EDAPortalZugangAenderung: nil-Felder bleiben unverändert.
type EDAPortalZugangAenderung struct {
	Aktiv     *bool
	Email     *string
	Passwort  *string // nur gesetzt, wenn ein neues Passwort kommt
	PortalID  *string // "" = wieder automatisch suchen
	AutoAbruf *bool
}

// SpeichereZugang legt den Zugang an oder ändert ihn.
func (r *EDAPortalRepository) SpeichereZugang(ctx context.Context, eegID, userID uuid.UUID, a EDAPortalZugangAenderung) error {
	var pwEnc *string
	if a.Passwort != nil {
		enc, err := crypto.Encrypt(r.encKey, *a.Passwort)
		if err != nil {
			return fmt.Errorf("encrypt: %w", err)
		}
		pwEnc = &enc
	}
	var manuell *bool
	if a.PortalID != nil {
		m := *a.PortalID != ""
		manuell = &m
	}
	_, err := r.db.Exec(ctx, `
		INSERT INTO eda_portal_zugang (eeg_id, aktiv, email, passwort_enc, portal_id, portal_id_manuell, auto_abruf, aktualisiert_am, aktualisiert_von)
		VALUES ($1, coalesce($2, false), coalesce($3, ''), coalesce($4, ''), coalesce($5, ''), coalesce($6, false), coalesce($7, false), now(), $8)
		ON CONFLICT (eeg_id) DO UPDATE SET
			aktiv             = coalesce($2, eda_portal_zugang.aktiv),
			email             = coalesce($3, eda_portal_zugang.email),
			passwort_enc      = coalesce($4, eda_portal_zugang.passwort_enc),
			portal_id         = CASE WHEN $5::text IS NOT NULL THEN $5
			                         WHEN $3::text IS NOT NULL AND $3 <> eda_portal_zugang.email AND NOT eda_portal_zugang.portal_id_manuell THEN ''
			                         ELSE eda_portal_zugang.portal_id END,
			portal_id_manuell = coalesce($6, eda_portal_zugang.portal_id_manuell),
			auto_abruf        = coalesce($7, eda_portal_zugang.auto_abruf),
			aktualisiert_am   = now(),
			aktualisiert_von  = $8`,
		eegID, a.Aktiv, a.Email, pwEnc, a.PortalID, manuell, a.AutoAbruf, userID)
	return err
}

// MerkePortalID speichert eine über die RC-Nummer gefundene Portal-ID.
func (r *EDAPortalRepository) MerkePortalID(ctx context.Context, eegID uuid.UUID, portalID string) error {
	_, err := r.db.Exec(ctx, `UPDATE eda_portal_zugang SET portal_id = $2 WHERE eeg_id = $1 AND NOT portal_id_manuell`, eegID, portalID)
	return err
}

// LoescheZugang entfernt den Zugang (Abrufe und gesehene Nachrichten bleiben).
func (r *EDAPortalRepository) LoescheZugang(ctx context.Context, eegID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM eda_portal_zugang WHERE eeg_id = $1`, eegID)
	return err
}

// FaelligeAutoAbrufe: EEGs mit aktivem Zugang und täglichem Abruf, deren letzter
// erfolgreicher Abruf länger als `abstand` zurückliegt (oder die noch keinen hatten) und
// bei denen der letzte Versuch länger als `wiederholung` her ist.
func (r *EDAPortalRepository) FaelligeAutoAbrufe(ctx context.Context, abstand, wiederholung time.Duration) ([]uuid.UUID, error) {
	rows, err := r.db.Query(ctx, `
		SELECT z.eeg_id FROM eda_portal_zugang z
		 WHERE z.aktiv AND z.auto_abruf AND z.passwort_enc <> '' AND z.email <> ''
		   AND NOT EXISTS (SELECT 1 FROM eda_portal_abrufe a WHERE a.eeg_id = z.eeg_id
		                    AND a.status = 'fertig' AND a.gestartet_am > now() - $1::interval)
		   AND NOT EXISTS (SELECT 1 FROM eda_portal_abrufe a WHERE a.eeg_id = z.eeg_id
		                    AND a.gestartet_am > now() - $2::interval)
		 ORDER BY z.eeg_id`,
		fmt.Sprintf("%d seconds", int(abstand.Seconds())), fmt.Sprintf("%d seconds", int(wiederholung.Seconds())))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// EDAPortalAbruf ist ein Abruf mit Fortschritt bzw. Ergebnis.
type EDAPortalAbruf struct {
	ID             uuid.UUID  `json:"id"`
	EegID          uuid.UUID  `json:"eeg_id"`
	Status         string     `json:"status"`
	Ausloeser      string     `json:"ausloeser"`
	Von            string     `json:"von"`
	Bis            string     `json:"bis"`
	GestartetAm    time.Time  `json:"gestartet_am"`
	BeendetAm      *time.Time `json:"beendet_am,omitempty"`
	Seiten         int        `json:"seiten"`
	Nachrichten    int        `json:"nachrichten"`
	Bekannt        int        `json:"bekannt"`
	Eingelesen     int        `json:"eingelesen"`
	OhneZaehlpunkt int        `json:"ohne_zaehlpunkt"`
	Uebersprungen  int        `json:"uebersprungen"`
	Fehlerhaft     int        `json:"fehlerhaft"`
	// Nachgeholt: offene Nachrichten außerhalb des Zeitraums, erneut über ihre ID geholt.
	Nachgeholt        int      `json:"nachgeholt"`
	Werte             int      `json:"werte"`
	WerteL3           int      `json:"werte_l3"`
	WerteBehalten     int      `json:"werte_behalten"`
	ErsterTag         *string  `json:"erster_tag,omitempty"`
	LetzterTag        *string  `json:"letzter_tag,omitempty"`
	ZaehlpunkteFehlen []string `json:"zaehlpunkte_fehlen"`
	Meldung           string   `json:"meldung"`
	// Abschnitte (Kalendermonate nach Eingang): aktueller Abschnitt, Anzahl, Nachrichten im
	// aktuellen Abschnitt und letzter vollständig bearbeiteter Tag.
	Abschnitt            int     `json:"abschnitt"`
	Abschnitte           int     `json:"abschnitte"`
	AbschnittNachrichten int     `json:"abschnitt_nachrichten"`
	FertigBis            *string `json:"fertig_bis,omitempty"`
}

const edaPortalAbrufCols = `id, eeg_id, status, ausloeser, to_char(von, 'YYYY-MM-DD'), to_char(bis, 'YYYY-MM-DD'),
	gestartet_am, beendet_am, seiten, nachrichten, bekannt, eingelesen, ohne_zaehlpunkt, uebersprungen,
	fehlerhaft, werte, werte_l3, werte_behalten, to_char(erster_tag, 'YYYY-MM-DD'), to_char(letzter_tag, 'YYYY-MM-DD'),
	zaehlpunkte_fehlen, meldung, abschnitt, abschnitte, abschnitt_nachrichten, to_char(fertig_bis, 'YYYY-MM-DD'), nachgeholt`

func scanEDAPortalAbruf(row pgx.Row) (*EDAPortalAbruf, error) {
	var a EDAPortalAbruf
	err := row.Scan(&a.ID, &a.EegID, &a.Status, &a.Ausloeser, &a.Von, &a.Bis, &a.GestartetAm, &a.BeendetAm,
		&a.Seiten, &a.Nachrichten, &a.Bekannt, &a.Eingelesen, &a.OhneZaehlpunkt, &a.Uebersprungen,
		&a.Fehlerhaft, &a.Werte, &a.WerteL3, &a.WerteBehalten, &a.ErsterTag, &a.LetzterTag,
		&a.ZaehlpunkteFehlen, &a.Meldung, &a.Abschnitt, &a.Abschnitte, &a.AbschnittNachrichten, &a.FertigBis, &a.Nachgeholt)
	if err != nil {
		return nil, err
	}
	if a.ZaehlpunkteFehlen == nil {
		a.ZaehlpunkteFehlen = []string{}
	}
	return &a, nil
}

// StarteAbruf legt einen laufenden Abruf an; läuft schon einer: ErrEDAPortalAbrufLaeuft.
func (r *EDAPortalRepository) StarteAbruf(ctx context.Context, eegID uuid.UUID, ausloeser string, userID *uuid.UUID, von, bis time.Time) (*EDAPortalAbruf, error) {
	a, err := scanEDAPortalAbruf(r.db.QueryRow(ctx, `
		INSERT INTO eda_portal_abrufe (eeg_id, ausloeser, gestartet_von, von, bis)
		VALUES ($1, $2, $3, $4, $5) RETURNING `+edaPortalAbrufCols,
		eegID, ausloeser, userID, von, bis))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrEDAPortalAbrufLaeuft
	}
	return a, err
}

// AktualisiereAbruf schreibt Fortschritt bzw. Ergebnis.
func (r *EDAPortalRepository) AktualisiereAbruf(ctx context.Context, a *EDAPortalAbruf) error {
	_, err := r.db.Exec(ctx, `
		UPDATE eda_portal_abrufe SET status = $2, beendet_am = $3, seiten = $4, nachrichten = $5, bekannt = $6,
		       eingelesen = $7, ohne_zaehlpunkt = $8, uebersprungen = $9, fehlerhaft = $10, werte = $11,
		       werte_l3 = $12, werte_behalten = $13, erster_tag = $14::date, letzter_tag = $15::date,
		       zaehlpunkte_fehlen = $16, meldung = $17, abschnitt = $18, abschnitte = $19,
		       abschnitt_nachrichten = $20, fertig_bis = $21::date, nachgeholt = $22
		 WHERE id = $1`,
		a.ID, a.Status, a.BeendetAm, a.Seiten, a.Nachrichten, a.Bekannt, a.Eingelesen, a.OhneZaehlpunkt,
		a.Uebersprungen, a.Fehlerhaft, a.Werte, a.WerteL3, a.WerteBehalten, a.ErsterTag, a.LetzterTag,
		a.ZaehlpunkteFehlen, a.Meldung, a.Abschnitt, a.Abschnitte, a.AbschnittNachrichten, a.FertigBis, a.Nachgeholt)
	return err
}

// BeendeVerwaisteAbrufe: Abrufe, die beim Neustart der API noch „laeuft“ waren.
func (r *EDAPortalRepository) BeendeVerwaisteAbrufe(ctx context.Context) (int64, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE eda_portal_abrufe SET status = 'abgebrochen', beendet_am = now(),
		       meldung = 'Abgebrochen, weil der Server neu gestartet wurde. Ein neuer Abruf setzt fort.'
		 WHERE status = 'laeuft'`)
	return tag.RowsAffected(), err
}

// Abrufe listet die letzten Abrufe einer EEG.
func (r *EDAPortalRepository) Abrufe(ctx context.Context, eegID uuid.UUID, limit int) ([]EDAPortalAbruf, error) {
	rows, err := r.db.Query(ctx, `SELECT `+edaPortalAbrufCols+` FROM eda_portal_abrufe
		WHERE eeg_id = $1 ORDER BY gestartet_am DESC LIMIT $2`, eegID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EDAPortalAbruf{}
	for rows.Next() {
		a, err := scanEDAPortalAbruf(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// Abruf liest einen Abruf der EEG.
func (r *EDAPortalRepository) Abruf(ctx context.Context, eegID, id uuid.UUID) (*EDAPortalAbruf, error) {
	return scanEDAPortalAbruf(r.db.QueryRow(ctx, `SELECT `+edaPortalAbrufCols+` FROM eda_portal_abrufe
		WHERE eeg_id = $1 AND id = $2`, eegID, id))
}

// LetzterErfolg: Beginn des letzten fertigen Abrufs (nil = noch keiner).
func (r *EDAPortalRepository) LetzterErfolg(ctx context.Context, eegID uuid.UUID) (*time.Time, error) {
	var t *time.Time
	err := r.db.QueryRow(ctx, `SELECT max(gestartet_am) FROM eda_portal_abrufe WHERE eeg_id = $1 AND status = 'fertig'`, eegID).Scan(&t)
	return t, err
}

// Fortsetzung: spätester fertig_bis eines nach `nach` gestarteten Abrufs (nil = alle), der
// bei oder vor `ab` begann. So setzt ein neuer Abruf nach einem Abbruch beim letzten
// vollständig bearbeiteten Tag fort.
func (r *EDAPortalRepository) Fortsetzung(ctx context.Context, eegID uuid.UUID, ab time.Time, nach *time.Time) (*time.Time, error) {
	var t *time.Time
	err := r.db.QueryRow(ctx, `
		SELECT max(fertig_bis)::timestamp FROM eda_portal_abrufe
		 WHERE eeg_id = $1 AND fertig_bis IS NOT NULL AND von <= $2::date
		   AND ($3::timestamptz IS NULL OR gestartet_am > $3)`, eegID, ab, nach).Scan(&t)
	if t != nil {
		u := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		t = &u
	}
	return t, err
}

// EDAPortalNachricht ist der Stand einer gesehenen Nachricht.
type EDAPortalNachricht struct {
	MessageID      string
	ConversationID string
	Zaehlpunkt     string
	PortalErstellt *time.Time
	Status         string // eingelesen | teilweise | ohne_zaehlpunkt | uebersprungen | fehler
	Werte          int
	ErsterWert     *time.Time
	LetzterWert    *time.Time
	Meldung        string
	Versuche       int // nur beim Lesen (OffeneNachrichten)
}

// zpStandSQL: Prüfsumme der Zählpunkt-Zeilen einer Nummer in der EEG (ID, Registriert
// seit, Abgemeldet am). Ändert sie sich, kann eine Nachricht, die vorher keinem
// angemeldeten Zählpunkt zuzuordnen war, jetzt passen. Platzhalter: EEG, Zählpunkt.
const zpStandSQL = `md5(coalesce((SELECT string_agg(mp.id::text || ':' || coalesce(mp.registriert_seit::text, '-') || ':' || coalesce(mp.abgemeldet_am::text, '-'), ',' ORDER BY mp.id)
	FROM meter_points mp WHERE mp.eeg_id = %s AND mp.zaehlpunkt = %s), ''))`

// BekannteNachrichten liefert message_id → Status aller gesehenen Nachrichten der EEG
// zu den angegebenen IDs.
func (r *EDAPortalRepository) BekannteNachrichten(ctx context.Context, eegID uuid.UUID, ids []string) (map[string]EDAPortalNachrichtStand, error) {
	out := map[string]EDAPortalNachrichtStand{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.Query(ctx, `SELECT n.message_id, n.status, n.versuche,
		       n.status IN ('ohne_zaehlpunkt', 'teilweise') AND n.zp_stand <> `+fmt.Sprintf(zpStandSQL, "n.eeg_id", "n.zaehlpunkt")+`
		  FROM eda_portal_nachrichten n
		 WHERE n.eeg_id = $1 AND n.message_id = ANY($2)`, eegID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var st EDAPortalNachrichtStand
		if err := rows.Scan(&id, &st.Status, &st.Versuche, &st.Nachholen); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// EDAPortalNachrichtStand: Status und Zahl der Versuche einer gesehenen Nachricht.
type EDAPortalNachrichtStand struct {
	Status   string
	Versuche int
	// Nachholen: Status ohne_zaehlpunkt/teilweise, und die Zählpunkt-Zeilen haben sich
	// seit dem letzten Versuch geändert.
	Nachholen bool
}

// OffeneNachrichten: Nachrichten, die einen neuen Versuch brauchen und in diesem Abruf
// (seit `vor`) noch nicht bearbeitet wurden — fehlerhafte mit weniger als maxVersuche
// Versuchen sowie ohne_zaehlpunkt/teilweise, deren Zählpunkt sich seitdem geändert hat.
// Älteste zuerst, höchstens limit.
func (r *EDAPortalRepository) OffeneNachrichten(ctx context.Context, eegID uuid.UUID, vor time.Time, maxVersuche, limit int) ([]EDAPortalNachricht, error) {
	rows, err := r.db.Query(ctx, `
		SELECT n.message_id, n.conversation_id, n.zaehlpunkt, n.portal_erstellt, n.status, n.versuche
		  FROM eda_portal_nachrichten n
		 WHERE n.eeg_id = $1 AND n.aktualisiert_am < $2
		   AND ((n.status = 'fehler' AND n.versuche < $3)
		     OR (n.status IN ('ohne_zaehlpunkt', 'teilweise') AND n.zp_stand <> `+fmt.Sprintf(zpStandSQL, "n.eeg_id", "n.zaehlpunkt")+`))
		 ORDER BY n.portal_erstellt NULLS LAST, n.message_id
		 LIMIT $4`, eegID, vor, maxVersuche, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EDAPortalNachricht
	for rows.Next() {
		var n EDAPortalNachricht
		if err := rows.Scan(&n.MessageID, &n.ConversationID, &n.Zaehlpunkt, &n.PortalErstellt, &n.Status, &n.Versuche); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// NeuereNachricht: Gibt es für den Zählpunkt eine schon eingelesene Nachricht, die das
// Portal später erstellt hat als `erstellt` und deren Werte den Zeitraum erster..letzter
// berühren? Dann darf die (ältere) Nachricht bei gleicher Qualität nichts überschreiben.
func (r *EDAPortalRepository) NeuereNachricht(ctx context.Context, eegID uuid.UUID, zaehlpunkt, messageID string, erstellt, erster, letzter time.Time) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM eda_portal_nachrichten
		 WHERE eeg_id = $1 AND zaehlpunkt = $2 AND message_id <> $3
		   AND status IN ('eingelesen', 'teilweise') AND portal_erstellt > $4
		   AND erster_wert <= $6 AND letzter_wert >= $5)`,
		eegID, zaehlpunkt, messageID, erstellt, erster, letzter).Scan(&ok)
	return ok, err
}

// MerkeNachricht schreibt den Stand einer Nachricht (Versuche zählen hoch) samt
// Prüfsumme der Zählpunkt-Zeilen zu diesem Zeitpunkt.
func (r *EDAPortalRepository) MerkeNachricht(ctx context.Context, eegID, abrufID uuid.UUID, n EDAPortalNachricht) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO eda_portal_nachrichten (eeg_id, message_id, conversation_id, zaehlpunkt, portal_erstellt,
		       status, werte, erster_wert, letzter_wert, meldung, abruf_id, zp_stand)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, `+fmt.Sprintf(zpStandSQL, "$1", "$4::text")+`)
		ON CONFLICT (eeg_id, message_id) DO UPDATE SET
		       zp_stand = `+fmt.Sprintf(zpStandSQL, "$1", "CASE WHEN EXCLUDED.zaehlpunkt <> '' THEN EXCLUDED.zaehlpunkt ELSE eda_portal_nachrichten.zaehlpunkt END")+`,
		       status = EXCLUDED.status, werte = EXCLUDED.werte, erster_wert = EXCLUDED.erster_wert,
		       letzter_wert = EXCLUDED.letzter_wert, meldung = EXCLUDED.meldung, abruf_id = EXCLUDED.abruf_id,
		       zaehlpunkt = CASE WHEN EXCLUDED.zaehlpunkt <> '' THEN EXCLUDED.zaehlpunkt ELSE eda_portal_nachrichten.zaehlpunkt END,
		       versuche = eda_portal_nachrichten.versuche + 1, aktualisiert_am = clock_timestamp()`,
		eegID, n.MessageID, n.ConversationID, n.Zaehlpunkt, n.PortalErstellt, n.Status, n.Werte,
		n.ErsterWert, n.LetzterWert, n.Meldung, abrufID)
	return err
}

// ZaehlpunktBekannt: Gibt es in der EEG einen Zählpunkt mit dieser Nummer (egal ob aktiv)?
func (r *EDAPortalRepository) ZaehlpunktBekannt(ctx context.Context, eegID uuid.UUID, zaehlpunkt string) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meter_points WHERE eeg_id = $1 AND zaehlpunkt = $2 AND registriert_seit IS NOT NULL)`, eegID, zaehlpunkt).Scan(&ok)
	return ok, err
}

// UpsertBessereQualitaet schreibt Messwerte wie BulkUpsert, überschreibt einen vorhandenen
// Wert aber nur, wenn der neue mindestens gleich gute Qualität hat (L1 > L2 > L0/leer > L3).
// Bei Gleichstand gewinnt der neue Wert, also die spätere Nachricht. So verdrängt eine
// ältere geschätzte Nachricht (L3) nie einen schon gemessenen Wert.
//
// nurEchtBesser: überschreibt nur bei strikt besserer Qualität (füllt sonst nur Lücken).
// Für Nachrichten, zu denen schon eine später erstellte Nachricht desselben Zählpunkts
// eingelesen ist — etwa eine ältere Nachricht, die nach einem Fehler erst jetzt nachgeholt
// wird —, damit sie eine spätere Korrektur des Netzbetreibers nicht verdrängt.
//
// Bewusst anders als der EDA-Mail-Weg (BulkUpsert, die zuletzt verarbeitete Nachricht
// gewinnt immer): Der Portal-Abruf liest ganze Zeiträume nach und holt alte Nachrichten
// erneut; ohne diese Regel würde ein Nachlesen gemessene Werte durch alte Schätzungen
// ersetzen. Liefert die Zahl der geschriebenen Werte.
func (r *ReadingRepository) UpsertBessereQualitaet(ctx context.Context, readings []domain.EnergyReading, nurEchtBesser bool) (int, error) {
	const rang = `CASE %s WHEN 'L1' THEN 3 WHEN 'L2' THEN 2 WHEN 'L3' THEN 0 ELSE 1 END`
	vergleich := ` >= `
	if nurEchtBesser {
		vergleich = ` > `
	}
	return r.bulkWrite(ctx, readings, `ON CONFLICT (meter_point_id, ts) DO UPDATE
		        SET wh_total     = EXCLUDED.wh_total,
		            wh_community = EXCLUDED.wh_community,
		            wh_self      = EXCLUDED.wh_self,
		            source       = EXCLUDED.source,
		            quality      = EXCLUDED.quality
		      WHERE `+fmt.Sprintf(rang, "EXCLUDED.quality")+vergleich+fmt.Sprintf(rang, "energy_readings.quality"), "upsert")
}
