package importer

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
)

const hdrScaledGen = "Erzeugung lt. Messung entsprechend dem Teilnahmefaktor und EC-ID [KWH]"

// writeGenerationColumns builds a minimal Energiedaten workbook with one generation meter,
// one column per header and one data row with the given cell values ("" = empty cell).
func writeGenerationColumns(t *testing.T, headers []string, cells []interface{}) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "Energiedaten"); err != nil {
		t.Fatal(err)
	}
	meterRow := []interface{}{"MeteringPointId"}
	dirRow := []interface{}{"Energydirection"}
	codeRow := []interface{}{"MeterCode"}
	dataRow := []interface{}{"01.07.2026 12:00:00"}
	for i, h := range headers {
		meterRow = append(meterRow, "AT0000000000000000000000000000001")
		dirRow = append(dirRow, "GENERATION")
		codeRow = append(codeRow, h)
		dataRow = append(dataRow, cells[i])
	}
	for i, row := range [][]interface{}{meterRow, dirRow, codeRow, dataRow} {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Energiedaten", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "energiedaten.xlsx")
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func parseOneGenerationRow(t *testing.T, path string) (total, community, self float64) {
	t.Helper()
	rows, err := ParseEnergieDaten(path)
	if err != nil {
		t.Fatalf("ParseEnergieDaten: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	return rows[0].WhTotal, rows[0].WhCommunity, rows[0].WhSelf
}

// Teilnahmefaktor 60 %: the Netzbetreiber reports G.01 = 10 (whole plant), G.01T = 6
// (× 60 %) and Restüberschuss (P.01T) = 2 on the 60 % basis. The EDA path
// (eda.buildReadingsFromCRMsg, see TestBuildReadingsFromCRMsg_GenerationTotalAlwaysPlainCommunityFromScaled)
// stores wh_total = G.01 = 10 and wh_community = G.01T − P.01T = 4. The XLSX import must give
// the same — before, it computed 10 − 2 = 8 and credited the generator twice as much.
// Every column order the export might use is checked.
func TestParseEnergieDaten_Teilnahmefaktor60_SameAsEDA(t *testing.T) {
	orders := map[string]struct {
		headers []string
		cells   []interface{}
	}{
		"export order": {
			[]string{hdrTotalGen, hdrScaledGen, hdrGUe, hdrRest},
			[]interface{}{10.0, 6.0, 0.0, 2.0},
		},
		"Restüberschuss first": {
			[]string{hdrRest, hdrScaledGen, hdrTotalGen},
			[]interface{}{2.0, 6.0, 10.0},
		},
	}
	for name, o := range orders {
		total, community, _ := parseOneGenerationRow(t, writeGenerationColumns(t, o.headers, o.cells))
		if abs(total-10) > 1e-9 {
			t.Errorf("%s: wh_total = %v, want 10 (G.01, as in the EDA path)", name, total)
		}
		if abs(community-4) > 1e-9 {
			t.Errorf("%s: wh_community = %v, want 4 (G.01T 6 − Restüberschuss 2, as in the EDA path)", name, community)
		}
	}
}

// Teilnahmefaktor 100 %: G.01T equals G.01, result identical to before (10 − 2 = 8).
func TestParseEnergieDaten_Teilnahmefaktor100_Unchanged(t *testing.T) {
	total, community, _ := parseOneGenerationRow(t, writeGenerationColumns(t,
		[]string{hdrTotalGen, hdrScaledGen, hdrGUe, hdrRest},
		[]interface{}{10.0, 10.0, 0.0, 2.0}))
	if abs(total-10) > 1e-9 || abs(community-8) > 1e-9 {
		t.Errorf("wh_total/wh_community = %v/%v, want 10/8", total, community)
	}
}

// Without a Teilnahmefaktor column (older exports) or with an empty cell there, the basis
// stays the full generation — like the EDA path when no G.01T arrives.
func TestParseEnergieDaten_NoScaledValue_FallsBackToTotal(t *testing.T) {
	_, withoutColumn, _ := parseOneGenerationRow(t, writeGenerationColumns(t,
		[]string{hdrTotalGen, hdrRest}, []interface{}{10.0, 2.0}))
	_, emptyCell, _ := parseOneGenerationRow(t, writeGenerationColumns(t,
		[]string{hdrTotalGen, hdrScaledGen, hdrRest}, []interface{}{10.0, "", 2.0}))
	if abs(withoutColumn-8) > 1e-9 {
		t.Errorf("without G.01T column: wh_community = %v, want 8", withoutColumn)
	}
	if abs(emptyCell-8) > 1e-9 {
		t.Errorf("empty G.01T cell: wh_community = %v, want 8", emptyCell)
	}
}

// A G.01T cell that is filled but not a number (e.g. "-" for "no value") must not be read
// as 0 — that would set the community share to 0 − Restüberschuss, clamped to 0. It falls
// back to G.01 like an empty cell.
func TestParseEnergieDaten_ScaledValueNotNumeric_FallsBackToTotal(t *testing.T) {
	for _, cell := range []string{"-", "n/a"} {
		total, community, _ := parseOneGenerationRow(t, writeGenerationColumns(t,
			[]string{hdrTotalGen, hdrScaledGen, hdrRest}, []interface{}{10.0, cell, 2.0}))
		if abs(total-10) > 1e-9 || abs(community-8) > 1e-9 {
			t.Errorf("G.01T cell %q: wh_total/wh_community = %v/%v, want 10/8", cell, total, community)
		}
	}
}

// "Gemeinschaftsüberschuss" (fallback for exports without Restüberschuss) is the surplus of
// the whole plant, not of the community's share — so it is still subtracted from G.01.
func TestParseEnergieDaten_SurplusFallback_KeepsFullBasis(t *testing.T) {
	_, community, _ := parseOneGenerationRow(t, writeGenerationColumns(t,
		[]string{hdrTotalGen, hdrScaledGen, hdrGUe}, []interface{}{10.0, 6.0, 2.0}))
	if abs(community-8) > 1e-9 {
		t.Errorf("wh_community = %v, want 8 (G.01 − Gemeinschaftsüberschuss)", community)
	}
}
