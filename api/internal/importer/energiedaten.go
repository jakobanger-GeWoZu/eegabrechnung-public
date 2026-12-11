package importer

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // IANA-Zeitzonen eingebettet (Alpine-Container hat keine)

	"github.com/lutzerb/eegabrechnung/internal/domain"
	"github.com/xuri/excelize/v2"
)

// colType identifies which value a column contains.
type colType int

const (
	colTypeUnknown   colType = iota
	colTypeTotal             // "Gesamtverbrauch" / "Gesamte gemeinschaftliche Erzeugung"
	colTypeCommunity         // "Anteil gemeinschaftliche" (consumption only)
	colTypeSelf              // "Eigendeckung gemeinschaftliche" but NOT "aus erneuerbarer"
	colTypeResidual          // "Restüberschuss bei EG und je ZP" = grid export for generation meters
	// colTypeSurplusFallback: "Gesamt/Überschusserzeugung, Gemeinschaftsüberschuss". Older
	// EDA exports (and e.g. the TEST_EEG fixture) carry the grid export of a generation meter
	// only in this column; their own summary balances as Erzeugung = Gemeinschaftsüberschuss +
	// Eigendeckung. Newer exports have BOTH columns, and there this one is empty — so it is
	// used only for meters that have no "Restüberschuss" column at all.
	colTypeSurplusFallback
)

func classifyColumn(header string) colType {
	h := strings.ToLower(header)
	switch {
	// ── Consumption columns ───────────────────────────────────────────────────
	case strings.Contains(h, "gesamtverbrauch"):
		return colTypeTotal
	case strings.Contains(h, "anteil gemeinschaftliche"):
		return colTypeCommunity
	case strings.Contains(h, "eigendeckung gemeinschaftliche") && !strings.Contains(h, "aus erneuerbarer"):
		return colTypeSelf
	// ── Generation columns ────────────────────────────────────────────────────
	// "Gesamte gemeinschaftliche Erzeugung" = total physical generation at this meter
	case strings.Contains(h, "gesamte gemeinschaftliche erzeugung"):
		return colTypeTotal
	// "Restüberschuss bei EG und je ZP" = grid export (Netzanteil); community = total - residual
	case strings.Contains(h, "restüberschuss bei eg"):
		return colTypeResidual
	case strings.Contains(h, "gemeinschaftsüberschuss"):
		return colTypeSurplusFallback
	// "Erzeugung lt. Messung entsprechend dem Teilnahmefaktor" = total × factor, NOT community share
	// → ignored: community is derived from total - residual instead
	case strings.Contains(h, "erzeugung lt. messung"):
		return colTypeUnknown
	default:
		return colTypeUnknown
	}
}

// ParseEnergieDaten parses an energy data XLSX file.
// Works for both Format A (TEST_EEG_Report) and Format B (RC105970).
// Format A ist der ältere Aufbau des Portal-Exports ("MeteringpointID", "Period start").
// Die Testdatei dazu ist die Beispieldatei aus eegfaktura (Testgemeinschaft TE100100,
// erfundene Zählpunkte, nachträglich bis Mai verlängert) und in fester Zeit ohne
// Sommerzeit erzeugt; ihre Uhrzeiten am 26.03.2023 02:00–02:45 meldet
// ParseEnergieDatenMitHinweisen.
//
// A BEG (Bürgerenergiegemeinschaft) can span multiple Netzbetreiber, and the EDA portal
// export then contains one combined "Energiedaten" sheet plus a per-Netzbetreiber
// "Energiedaten_<NB-Kennung>" sheet for each one — e.g. "Energiedaten_AT008100",
// "Energiedaten_AT008000". Observed exports have the combined sheet as a superset of the
// per-NB ones, but that isn't guaranteed by the portal, so all matching sheets are parsed
// and merged, deduplicating by (Zählpunkt, timestamp) — a plain single-NB export still has
// just the one "Energiedaten" sheet and behaves exactly as before.
func ParseEnergieDaten(path string) ([]domain.EnergyRow, error) {
	rows, _, err := ParseEnergieDatenMitHinweisen(path)
	return rows, err
}

// EnergieDatenHinweise sammelt, was beim Lesen nicht übernommen wurde.
type EnergieDatenHinweise struct {
	// NichtVorhandeneUhrzeiten: Zeilen mit einer Uhrzeit, die es in Wiener Ortszeit nicht
	// gibt (02:00–02:45 am Tag der Umstellung auf Sommerzeit), aufsteigend, je Uhrzeit
	// einmal. Echte EDA-Portal-Exporte enthalten sie nicht; kommen sie vor, steht die
	// Datei vermutlich nicht in Wiener Ortszeit.
	NichtVorhandeneUhrzeiten []time.Time
}

// Text liefert den Hinweis für die Oberfläche, leer wenn es nichts zu melden gibt.
func (h EnergieDatenHinweise) Text() string {
	n := len(h.NichtVorhandeneUhrzeiten)
	if n == 0 {
		return ""
	}
	tage := []string{}
	seen := map[string]bool{}
	for _, t := range h.NichtVorhandeneUhrzeiten {
		d := t.Format("02.01.2006")
		if !seen[d] {
			seen[d] = true
			tage = append(tage, d)
		}
	}
	return fmt.Sprintf("%d Viertelstunde(n) am %s mit einer Uhrzeit zwischen 02:00 und 02:59 wurden nicht importiert: "+
		"Diese Uhrzeit gibt es in Wien nicht (Umstellung auf Sommerzeit). Exporte des EDA-Portals enthalten sie nicht. "+
		"Die Datei steht daher vermutlich nicht in Wiener Ortszeit – bitte prüfen, bevor mit diesen Werten abgerechnet wird.",
		n, strings.Join(tage, ", "))
}

// ParseEnergieDatenMitHinweisen ist ParseEnergieDaten plus die Liste dessen, was nicht
// übernommen wurde (siehe EnergieDatenHinweise).
func ParseEnergieDatenMitHinweisen(path string) ([]domain.EnergyRow, EnergieDatenHinweise, error) {
	f, err := excelize.OpenFile(path, xlsxOptions)
	if err != nil {
		return nil, EnergieDatenHinweise{}, fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	var sheetNames []string
	for _, name := range f.GetSheetList() {
		if name == "Energiedaten" || strings.HasPrefix(name, "Energiedaten_") {
			sheetNames = append(sheetNames, name)
		}
	}
	if len(sheetNames) == 0 {
		return nil, EnergieDatenHinweise{}, fmt.Errorf("no Energiedaten sheet found")
	}
	// Parse the combined sheet first (if present) so it wins ties when merging.
	sort.Slice(sheetNames, func(i, j int) bool {
		if sheetNames[i] == "Energiedaten" {
			return true
		}
		if sheetNames[j] == "Energiedaten" {
			return false
		}
		return sheetNames[i] < sheetNames[j]
	})

	type rowKey struct {
		meter string
		ts    int64
	}
	seen := map[rowKey]bool{}
	var hinweise EnergieDatenHinweise
	lueckeSeen := map[time.Time]bool{}
	var result []domain.EnergyRow
	var lastErr error
	for _, sheetName := range sheetNames {
		rows, err := f.GetRows(sheetName)
		if err != nil {
			lastErr = fmt.Errorf("get rows for sheet %q: %w", sheetName, err)
			continue
		}
		sheetRows, luecke, err := parseEnergieDatenSheet(rows)
		if err != nil {
			lastErr = fmt.Errorf("sheet %q: %w", sheetName, err)
			continue
		}
		for _, w := range luecke {
			if !lueckeSeen[w] {
				lueckeSeen[w] = true
				hinweise.NichtVorhandeneUhrzeiten = append(hinweise.NichtVorhandeneUhrzeiten, w)
			}
		}
		for _, r := range sheetRows {
			key := rowKey{r.MeterID, r.Ts.Unix()}
			if seen[key] {
				continue
			}
			seen[key] = true
			result = append(result, r)
		}
	}
	if result == nil && lastErr != nil {
		return nil, EnergieDatenHinweise{}, lastErr
	}
	sort.Slice(hinweise.NichtVorhandeneUhrzeiten, func(i, j int) bool {
		return hinweise.NichtVorhandeneUhrzeiten[i].Before(hinweise.NichtVorhandeneUhrzeiten[j])
	})
	return result, hinweise, nil
}

// parseEnergieDatenSheet parses the rows of a single Energiedaten worksheet (either the
// combined sheet or a per-Netzbetreiber one — they share the same layout).
//
// luecke enthält die Wanduhrzeiten der Zeilen, die es in Wiener Ortszeit nicht gibt und
// die deshalb nicht übernommen wurden.
func parseEnergieDatenSheet(rows [][]string) (result []domain.EnergyRow, luecke []time.Time, err error) {
	// Step 1: find meter row and metercode row
	meterRowIdx := -1
	metercodeRowIdx := -1
	directionRowIdx := -1

	for i, row := range rows {
		if len(row) == 0 {
			continue
		}
		col0 := strings.ToLower(strings.TrimSpace(row[0]))
		if meterRowIdx < 0 && strings.Contains(col0, "meteringp") {
			meterRowIdx = i
		}
		if metercodeRowIdx < 0 && strings.Contains(col0, "meterc") {
			metercodeRowIdx = i
		}
		if directionRowIdx < 0 && strings.Contains(col0, "direction") {
			directionRowIdx = i
		}
	}

	if meterRowIdx < 0 {
		return nil, nil, fmt.Errorf("meter row not found")
	}
	if metercodeRowIdx < 0 {
		return nil, nil, fmt.Errorf("metercode row not found")
	}

	meterRow := padRow(rows[meterRowIdx])
	metercodeRow := padRow(rows[metercodeRowIdx])

	// Step 2: build col → meter_id mapping (skip "MM", "TOTAL", empty)
	colToMeter := map[int]string{}
	currentMeter := ""
	for i := 1; i < len(meterRow); i++ {
		v := strings.TrimSpace(meterRow[i])
		if v == "" || strings.ToUpper(v) == "MM" || strings.ToUpper(v) == "TOTAL" {
			// Carry currentMeter for adjacent "MM" columns in Format B
			if v == "" || strings.ToUpper(v) == "TOTAL" {
				continue
			}
			// "MM" col: keep same meter
			if currentMeter != "" {
				colToMeter[i] = currentMeter
			}
			continue
		}
		currentMeter = v
		colToMeter[i] = currentMeter
	}

	// Step 3: build col → colType mapping
	colToType := map[int]colType{}
	for i := 1; i < len(metercodeRow); i++ {
		v := strings.TrimSpace(metercodeRow[i])
		if v == "" || strings.ToUpper(v) == "MM" {
			continue
		}
		ct := classifyColumn(v)
		if ct != colTypeUnknown {
			colToType[i] = ct
		}
	}

	// Step 4: build direction map per meter
	directionByMeter := map[string]string{}
	if directionRowIdx >= 0 {
		dirRow := padRow(rows[directionRowIdx])
		for i := 1; i < len(dirRow); i++ {
			meter, ok := colToMeter[i]
			if !ok {
				continue
			}
			v := strings.TrimSpace(dirRow[i])
			if v != "" {
				directionByMeter[meter] = v
			}
		}
	}

	// Step 5: find first data row — first row where col[0] is a parseable datetime
	dataStartIdx := -1
	for i := metercodeRowIdx + 1; i < len(rows); i++ {
		if len(rows[i]) == 0 {
			continue
		}
		if _, err := parseDateTime(rows[i][0]); err == nil {
			dataStartIdx = i
			break
		}
	}
	if dataStartIdx < 0 {
		return nil, nil, fmt.Errorf("no data rows found")
	}

	// Step 6: collect which cols we actually care about per meter
	// For each meter we want: total, community, self, residual columns
	//
	// Each value column can be immediately followed by an "MM"-labeled quality column
	// carrying the per-interval quality code (L0/L1/L2/L3) for that value — e.g. column
	// "Gesamtverbrauch..." at index N, its per-interval quality at index N+1 (meter row
	// says "MM", metercode row is blank there). Capture that companion column so the
	// quality can be read per data row below, instead of being silently discarded.
	type meterCols struct {
		total         int
		community     int
		self          int
		residual      int // grid export for generation meters; -1 if absent
		totalQual     int
		communityQual int
		selfQual      int
		residualQual  int
		// "Gemeinschaftsüberschuss" column, used as residual only when residual is absent.
		surplusFallback     int
		surplusFallbackQual int
	}
	isQualityCol := func(col int) bool {
		if col < 0 || col >= len(meterRow) {
			return false
		}
		return strings.ToUpper(strings.TrimSpace(meterRow[col])) == "MM"
	}
	meterColMap := map[string]*meterCols{}
	for col, meter := range colToMeter {
		ct, ok := colToType[col]
		if !ok {
			continue
		}
		mc := meterColMap[meter]
		if mc == nil {
			mc = &meterCols{total: -1, community: -1, self: -1, residual: -1, totalQual: -1, communityQual: -1, selfQual: -1, residualQual: -1,
				surplusFallback: -1, surplusFallbackQual: -1}
			meterColMap[meter] = mc
		}
		qualCol := -1
		if isQualityCol(col + 1) {
			qualCol = col + 1
		}
		switch ct {
		case colTypeTotal:
			if mc.total < 0 {
				mc.total = col
				mc.totalQual = qualCol
			}
		case colTypeCommunity:
			if mc.community < 0 {
				mc.community = col
				mc.communityQual = qualCol
			}
		case colTypeSelf:
			if mc.self < 0 {
				mc.self = col
				mc.selfQual = qualCol
			}
		case colTypeResidual:
			if mc.residual < 0 {
				mc.residual = col
				mc.residualQual = qualCol
			}
		case colTypeSurplusFallback:
			if mc.surplusFallback < 0 {
				mc.surplusFallback = col
				mc.surplusFallbackQual = qualCol
			}
		}
	}
	// Older export format: no "Restüberschuss" column → the grid export of a generation
	// meter is in "Gemeinschaftsüberschuss". Only for meters that also have a total column
	// (generation), never in addition to a real "Restüberschuss" column.
	for _, mc := range meterColMap {
		if mc.residual < 0 && mc.surplusFallback >= 0 && mc.total >= 0 {
			mc.residual = mc.surplusFallback
			mc.residualQual = mc.surplusFallbackQual
		}
	}

	// Step 7: parse data rows
	// result und luecke sind die benannten Rückgabewerte
	var prevTs time.Time // letzter Zeitpunkt dieses Blatts, für die doppelte Stunde im Oktober
	for i := dataStartIdx; i < len(rows); i++ {
		row := rows[i]
		if len(row) == 0 {
			continue
		}
		wall, err := parseDateTime(strings.TrimSpace(row[0]))
		if err != nil {
			continue // skip summary/header rows mixed in
		}
		ts, ok := viennaInstant(wall, prevTs)
		if !ok {
			// Uhrzeit gibt es in Wiener Ortszeit nicht (Sommerzeit-Lücke): nicht importieren,
			// sondern melden (ParseEnergieDatenMitHinweisen).
			luecke = append(luecke, wall)
			continue
		}
		prevTs = ts

		paddedRow := padRow(row)
		for meter, mc := range meterColMap {
			total := getFloat(paddedRow, mc.total)
			community := getFloat(paddedRow, mc.community)
			self := getFloat(paddedRow, mc.self)

			// For generation meters: derive community as total − residual (grid export).
			// This gives the actual EEG community share per 15-min interval.
			if mc.residual >= 0 {
				residual := getFloat(paddedRow, mc.residual)
				community = total - residual
				if community < 0 {
					community = 0
				}
			}

			// Only emit row if at least one value is present
			if mc.total < 0 && mc.community < 0 && mc.self < 0 && mc.residual < 0 {
				continue
			}

			// Quality: prefer the "total" column's own quality (Gesamtverbrauch/-erzeugung is
			// the primary billing quantity), falling back to whichever other component column
			// carries one. Empty string if the file has no "MM" quality columns at all (e.g.
			// a manually-built XLSX) — BulkUpsert then defaults it to L0.
			quality := getString(paddedRow, mc.totalQual)
			if quality == "" {
				quality = getString(paddedRow, mc.communityQual)
			}
			if quality == "" {
				quality = getString(paddedRow, mc.selfQual)
			}
			if quality == "" {
				quality = getString(paddedRow, mc.residualQual)
			}

			result = append(result, domain.EnergyRow{
				MeterID:     meter,
				Ts:          ts,
				WhTotal:     total,
				WhCommunity: community,
				WhSelf:      self,
				Quality:     quality,
			})
		}
		_ = directionByMeter // used for future direction-aware logic
	}

	return result, luecke, nil
}

// parseDateTime liest die Uhrzeit einer Datenzeile, wie sie im Blatt steht
// (Wanduhrzeit). Der Rückgabewert trägt nur Datum und Uhrzeit; die Zone (UTC) ist ein
// Platzhalter. Erst viennaInstant macht daraus den echten Zeitpunkt.
func parseDateTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	formats := []string{
		"02.01.2006 15:04:05",
		"02.01.2006 15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2.1.2006 15:04:05",
		"2.1.2006 15:04",
	}
	for _, fmt := range formats {
		if t, err := time.Parse(fmt, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse %q as datetime", s)
}

// importLoc ist die Zeitzone der Netzbetreiber-Exporte aus dem EDA-Portal.
var importLoc = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		panic("importer: Zeitzone Europe/Vienna nicht verfügbar: " + err.Error())
	}
	return loc
}()

// viennaInstant macht aus einer Wanduhrzeit des EDA-Portal-Exports (Wiener Ortszeit,
// Beginn der Viertelstunde) den echten Zeitpunkt. Früher wurde die Wanduhrzeit als UTC
// gespeichert; dadurch lagen alle Excel-Werte 1–2 Stunden zu spät, und EDA-Werte für
// dieselbe Viertelstunde landeten auf einem anderen Zeitpunkt (doppelt gezählt).
//
// Bei der Umstellung auf Winterzeit gibt es 02:00–02:45 zweimal. Die Zeilen stehen in
// zeitlicher Reihenfolge, deshalb gilt: Ist die Sommerzeit-Lesart nicht später als die
// vorige Zeile (prev), ist es das zweite Vorkommen (Winterzeit). Ohne vorige Zeile oder
// bei nur einem Vorkommen im Blatt bleibt es die erste (Sommerzeit).
//
// Uhrzeiten, die es in Wien nicht gibt (02:00–02:45 am Tag der Umstellung auf
// Sommerzeit), liefern ok = false. Sie werden nicht still auf 03:00 verschoben, weil sie
// dort mit der echten 03:00-Zeile zusammenfielen und einer der beiden Werte verloren ginge.
func viennaInstant(wall, prev time.Time) (ts time.Time, ok bool) {
	const layout = "2006-01-02 15:04:05"
	want := wall.Format(layout)
	base := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, time.UTC)
	var cands []time.Time
	for _, offset := range []time.Duration{2 * time.Hour, time.Hour} { // MESZ, dann MEZ
		c := base.Add(-offset)
		if c.In(importLoc).Format(layout) == want {
			cands = append(cands, c.In(importLoc))
		}
	}
	switch {
	case len(cands) == 0:
		return time.Time{}, false
	case len(cands) == 2 && !prev.IsZero() && !cands[0].After(prev):
		return cands[1], true
	default:
		return cands[0], true
	}
}

func padRow(row []string) []string {
	return row // excelize already returns nil for missing cells, but we return as-is
}

func getFloat(row []string, col int) float64 {
	if col < 0 || col >= len(row) {
		return 0
	}
	v := strings.TrimSpace(row[col])
	// Format B has "L1" quality suffix — ignore it (the paired "MM" column carries the
	// same code separately and is read via getString/getQualityCol instead).
	if strings.Contains(v, " ") {
		v = strings.Fields(v)[0]
	}
	// Remove thousands separator commas (Format A: "1,234.567")
	v = strings.ReplaceAll(v, ",", "")
	f, _ := strconv.ParseFloat(v, 64)
	return f
}

// getString returns the trimmed string value of a quality ("MM") column, or "" if col is
// absent (-1) or out of range.
func getString(row []string, col int) string {
	if col < 0 || col >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[col])
}
