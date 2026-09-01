package export

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"github.com/xuri/excelize/v2"
)

/*
Impor Excel Master Data — Eq. Class dan Type EGI.

Keduanya adalah kosakata yang dirujuk di mana-mana: units_db.class_name dan
employee_competencies.eq_class memakai KODE Eq. Class, sedangkan
units_db.egi dan employee_competencies.class_name memakai NAMA Type EGI —
kolom yang dicocokkan matcher alokasi otomatis. Karena itu barisnya dikunci
pada kolom yang benar-benar dirujuk (Kode / Type EGI), bukan pada `code`
yang hanya penanda baris.

Berbeda dari impor master generik yang lama, sheet ini memakai NAMA KOLOM
yang sebenarnya ("Eq. Class", "Type EGI") — bukan "Field A"/"Field B" yang
tidak memberi tahu admin apa pun tentang isi yang diharapkan.
*/

const (
	SheetEqClass = "Eq. Class"
	SheetEGIType = "Type EGI"
)

// MasterImportCategories adalah kategori yang punya impor terpandu.
// Kategori lain masih memakai jalur generik lama.
var MasterImportCategories = map[string]bool{"eqclass": true, "egi": true}

// EqClassSheetHeaders — master_eq_classes. `Kode` mengisi kolom code DAN
// name: seluruh sistem merujuk Eq. Class lewat name (form karyawan, form
// unit, seed migrasi 000026), sedangkan code hanya penanda baris.
var EqClassSheetHeaders = []string{"Kode", "Keterangan", "Aktif"}

// EGISheetHeaders — master_egi_types. Eq. Class DULU, mengikuti urutan baca
// form Master → Type EGI: kelasnya dipilih lebih dulu, baru nama typenya.
var EGISheetHeaders = []string{"Eq. Class", "Type EGI", "Aktif"}

var eqClassFieldAliases = map[string]string{
	"kode": "name", "code": "name", "kodeeqclass": "name",
	"eqclass": "name", "kelas": "name", "nama": "name", "name": "name",
	"keterangan": "desc", "deskripsi": "desc", "description": "desc",
	"kepanjangan": "desc",
	"aktif":       "active", "active": "active", "status": "active",
}

var egiFieldAliases = map[string]string{
	"eqclass": "eq", "kodeeqclass": "eq", "kelas": "eq", "kelasalat": "eq",
	"typeegi": "name", "tipeegi": "name", "type": "name", "nama": "name",
	"name": "name", "jenis": "name",
	"aktif": "active", "active": "active", "status": "active",
}

// MasterImportRow — satu baris sheet master apa adanya.
type MasterImportRow struct {
	Row int
	// Kunci baris: Kode (eqclass) atau Type EGI (egi).
	Name string
	// Keterangan (eqclass) atau kode Eq. Class induk (egi).
	Extra string
	// Kolom Aktif SEPERTI DITULIS; pengosongannya diartikan di parser
	// pemanggil supaya "kolom tidak ada" bisa dibedakan dari "ditulis
	// kosong".
	Active        string
	ActivePresent bool
}

// ParseMasterImportFile membaca sheet master untuk satu kategori.
// Sheet dicari berdasarkan nama; bila tak ada, sheet PERTAMA dipakai —
// supaya berkas yang di-save-as dari templat masih terbaca meski
// sheet-nya diganti nama.
func ParseMasterImportFile(category string, data []byte) ([]MasterImportRow, error) {
	aliases, sheetName, err := masterSheetSpec(category)
	if err != nil {
		return nil, err
	}

	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("berkas tidak dapat dibuka sebagai Excel: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("berkas tidak memiliki sheet")
	}
	sheet := findSheet(sheets, sheetName)
	if sheet == "" {
		sheet = sheets[0]
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q tidak terbaca: %w", sheet, err)
	}

	hdr, cols := masterHeaderIndex(rows, aliases)
	if hdr < 0 {
		return nil, fmt.Errorf(
			"sheet %q tidak punya baris header — kolom %q wajib ada",
			sheet, sheetName)
	}

	var out []MasterImportRow
	for i := hdr + 1; i < len(rows); i++ {
		fields := map[string]string{}
		present := map[string]bool{}
		for c, field := range cols {
			if c < len(rows[i]) {
				fields[field] = strings.TrimSpace(rows[i][c])
			}
			present[field] = true
		}
		if isAllEmpty(fields) || isExampleRow(rows[i]) {
			continue
		}
		out = append(out, MasterImportRow{
			Row:           i + 1,
			Name:          fields["name"],
			Extra:         fields["desc"] + fields["eq"], // hanya satu yang terisi per kategori
			Active:        fields["active"],
			ActivePresent: present["active"],
		})
	}
	return out, nil
}

func masterSheetSpec(category string) (aliases map[string]string, sheet string, err error) {
	switch category {
	case "eqclass":
		return eqClassFieldAliases, SheetEqClass, nil
	case "egi":
		return egiFieldAliases, SheetEGIType, nil
	}
	return nil, "", fmt.Errorf("kategori %q belum punya impor terpandu", category)
}

// masterHeaderIndex mencari baris header. Berbeda dari headerIndex milik
// impor karyawan, kunci wajibnya adalah kolom "name" kategori ini — sheet
// master memang tidak punya NIK.
func masterHeaderIndex(rows [][]string, aliases map[string]string) (int, map[int]string) {
	limit := len(rows)
	if limit > 15 {
		limit = 15
	}
	for i := 0; i < limit; i++ {
		found := map[int]string{}
		usedField := map[string]bool{}
		hasName := false
		for c, cell := range rows[i] {
			if isNoteHeader(cell) {
				continue
			}
			if field, ok := aliases[canonHeader(cell)]; ok {
				// Kolom KEDUA yang memetakan ke field yang sama diabaikan:
				// yang menang adalah yang paling kiri, bukan yang kebetulan
				// terakhir dikunjungi map.
				if !usedField[field] {
					found[c] = field
					usedField[field] = true
				}
				if field == "name" {
					hasName = true
				}
			}
		}
		if hasName {
			return i, found
		}
	}
	return -1, nil
}

// ParseActiveCell menerjemahkan kolom Aktif. Sengaja longgar dan
// dwibahasa: importir lama hanya menerima "true" secara harfiah, sehingga
// admin yang menulis "Ya" mendapat entri NONAKTIF tanpa satu pun pesan —
// entri yang lalu hilang dari setiap dropdown.
func ParseActiveCell(s string) (active bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return true, false
	case "ya", "y", "aktif", "true", "1", "yes", "active":
		return true, true
	case "tidak", "t", "n", "nonaktif", "non-aktif", "false", "0", "no", "inactive":
		return false, true
	}
	return true, false
}

// ── Template ──────────────────────────────────────────────────────────────

// GenerateMasterImportTemplate menghasilkan template satu sheet untuk satu
// kategori, berisi SATU baris contoh bertanda ExampleMarker (dilewati
// parser) dan — khusus Type EGI — sheet Referensi berisi kode Eq. Class
// yang sah, karena kolom itu wajib merujuk master yang sudah ada.
func GenerateMasterImportTemplate(category string, eqClasses [][2]string) ([]byte, error) {
	_, sheetName, err := masterSheetSpec(category)
	if err != nil {
		return nil, err
	}

	f := excelize.NewFile()
	defer f.Close()

	head, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1F3B57"}},
	})
	sample, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Italic: true, Color: "8A8A8A"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F4F4F4"}},
	})
	note, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Italic: true, Color: "B44A00"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFF3E0"}},
	})

	headers := EqClassSheetHeaders
	example := []string{"HD", "Heavy Dump Truck (60-100 t)", "Ya"}
	widths := []float64{14, 40, 10}
	if category == "egi" {
		headers = EGISheetHeaders
		example = []string{"HD", "HD 785 / 777", "Ya"}
		widths = []float64{14, 28, 10}
	}

	if _, err := f.NewSheet(sheetName); err != nil {
		return nil, err
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellValue(sheetName, cell, h)
		_ = f.SetCellStyle(sheetName, cell, cell, head)
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sheetName, col, col, widths[i])
	}
	for i, v := range example {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellValue(sheetName, cell, v)
		_ = f.SetCellStyle(sheetName, cell, cell, sample)
	}
	noteCol := len(headers) + 1
	hdrCell, _ := excelize.CoordinatesToCellName(noteCol, 1)
	_ = f.SetCellValue(sheetName, hdrCell, ExampleNoteHeader)
	_ = f.SetCellStyle(sheetName, hdrCell, hdrCell, head)
	noteCell, _ := excelize.CoordinatesToCellName(noteCol, 2)
	_ = f.SetCellValue(sheetName, noteCell, ExampleMarker)
	_ = f.SetCellStyle(sheetName, noteCell, noteCell, note)
	col, _ := excelize.ColumnNumberToName(noteCol)
	_ = f.SetColWidth(sheetName, col, col, 42)

	// Type EGI wajib menyebut Eq. Class yang SUDAH ada — impornya menolak
	// kelas tak dikenal, jadi daftarnya harus ikut di berkas atau admin
	// tidak punya cara tahu ejaan yang diterima.
	if category == "egi" {
		if _, err := f.NewSheet(SheetReference); err != nil {
			return nil, err
		}
		_ = f.SetCellValue(SheetReference, "A1", "Eq. Class")
		_ = f.SetCellValue(SheetReference, "B1", "Keterangan")
		for _, c := range []string{"A1", "B1"} {
			_ = f.SetCellStyle(SheetReference, c, c, head)
		}
		_ = f.SetColWidth(SheetReference, "A", "A", 14)
		_ = f.SetColWidth(SheetReference, "B", "B", 40)
		sorted := append([][2]string(nil), eqClasses...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i][0] < sorted[j][0] })
		for i, ec := range sorted {
			_ = f.SetCellValue(SheetReference, fmt.Sprintf("A%d", i+2), ec[0])
			_ = f.SetCellValue(SheetReference, fmt.Sprintf("B%d", i+2), ec[1])
		}
	}

	f.SetActiveSheet(1)
	_ = f.DeleteSheet("Sheet1")

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
