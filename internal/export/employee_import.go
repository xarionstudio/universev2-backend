package export

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

/*
Impor Excel Data Karyawan + Kompetensi Alat Berat.

BENTUK BERKAS — dua sheet, karena kompetensi adalah relasi satu-ke-banyak:
satu baris Excel = satu karyawan, sementara satu karyawan boleh memegang
beberapa Type EGI. Menaruhnya sebagai kolom berpasangan (Kelas 1..5) akan
membatasi jumlah kompetensi dan melebarkan sheet karyawan tiap kali master
bertambah; menaruhnya sebagai satu sel bertanda pisah membuat admin harus
mengetik format berdelimiter yang justru rawan salah.

  Sheet "Karyawan"    — satu baris per karyawan, dibaca BERDASARKAN NAMA
                        KOLOM (bukan urutan), jadi hasil Export bisa
                        langsung diimpor balik dan kolom baru tidak
                        merusak berkas lama yang beredar.
  Sheet "Kompetensi"  — satu baris per kompetensi: NIK | Eq. Class |
                        Type EGI | Masa Berlaku | No. Simper.
  Sheet "Referensi"   — daftar nilai sah (Eq. Class, Type EGI per kelas,
                        Departemen, Status). Hanya dibaca manusia; parser
                        mengabaikannya.

Kolom Riwayat Medis SENGAJA tidak ada di berkas ini: med_history dan
med_monitor hanya boleh dilihat/diubah pemegang modul RBAC `medical`
(migrasi 000030), dan berkas Excel beredar tanpa membawa permission.
*/

// ── Nama sheet & kolom ────────────────────────────────────────────────────

const (
	SheetEmployees    = "Karyawan"
	SheetCompetencies = "Kompetensi"
	SheetReference    = "Referensi"
)

// EmployeeSheetHeaders — urutan kolom sheet "Karyawan" pada template.
// Parser TIDAK bergantung pada urutan ini (lihat headerIndex), hanya
// template dan export yang memakainya.
var EmployeeSheetHeaders = []string{
	"NIK", "Nama", "Departemen", "Posisi", "Status", "Perusahaan",
	"Jenis Alat", "Simper", "Simper Exp", "Lisensi", "MCU",
	"Golongan Darah", "BPJS", "Mess", "Kamar", "No. HP",
	"Kontak Darurat", "Tgl Masuk", "Tgl Exp",
}

// CompetencySheetHeaders — urutan kolom sheet "Kompetensi".
var CompetencySheetHeaders = []string{
	"NIK", "Eq. Class", "Type EGI", "Masa Berlaku", "No. Simper",
}

// ExampleMarker menandai baris CONTOH yang ikut dikirim di template.
//
// Parser MELEWATI baris yang memuatnya. Contoh tanpa penanda adalah jebakan:
// admin yang lupa menghapusnya akan mengimpor "BUDI SANTOSO" sebagai
// karyawan sungguhan, dan preview hanya menampilkannya sebagai satu baris
// "Baru" di antara ratusan baris asli — mudah sekali terlewat. Teksnya
// ditulis apa adanya di kolom Keterangan supaya alasannya juga terbaca
// manusia, bukan hanya oleh parser.
const ExampleMarker = "CONTOH — hapus baris ini sebelum mengunggah"

// ExampleNoteHeader adalah kolom tempat penanda itu duduk.
//
// Namanya HARUS tidak bertabrakan dengan kolom data mana pun: sheet
// Eq. Class punya kolom "Keterangan" yang sungguhan, dan ketika kolom
// penanda ini juga bernama "Keterangan" keduanya memetakan ke field yang
// sama — nilainya lalu saling menimpa mengikuti urutan iterasi map yang
// acak. Parser juga membuang kolom ini lebih dulu (lihat isNoteHeader),
// jadi tabrakan serupa tidak bisa terulang lewat alias baru.
const ExampleNoteHeader = "Catatan Template"

// isNoteHeader: kolom penanda contoh, bukan kolom data. Dibuang sebelum
// pencocokan alias di kedua parser.
func isNoteHeader(cell string) bool {
	return strings.EqualFold(strings.TrimSpace(cell), ExampleNoteHeader)
}

// isExampleRow: benar bila salah satu sel baris ini adalah penanda contoh.
func isExampleRow(row []string) bool {
	for _, cell := range row {
		if strings.EqualFold(strings.TrimSpace(cell), ExampleMarker) {
			return true
		}
	}
	return false
}

// canonHeader menyeragamkan nama kolom agar ejaan bebas dari spasi, titik,
// garis bawah, dan kapitalisasi tetap cocok: "No. HP" == "no_hp" == "nohp".
func canonHeader(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// employeeFieldAliases memetakan kolom sheet ke field Employee. Beberapa
// ejaan per field supaya berkas lama (header versi export lama) dan berkas
// buatan admin sama-sama terbaca.
var employeeFieldAliases = map[string]string{
	"nik": "nik", "noinduk": "nik", "nomorinduk": "nik",
	"nama": "name", "namakaryawan": "name",
	"departemen": "dept", "dept": "dept", "bagian": "dept",
	"posisi": "pos", "jabatan": "pos",
	"status":     "status",
	"perusahaan": "company", "company": "company",
	"jenisalat": "equip", "alat": "equip",
	"simper": "simper", "nosimper": "simper", "simperno": "simper",
	"simperexp": "simperExp", "masaberlakusimper": "simperExp",
	"lisensi": "license", "license": "license", "sim": "license",
	"mcu": "mcu", "statusmcu": "mcu",
	"golongandarah": "blood", "goldarah": "blood", "gd": "blood",
	"bpjs": "bpjs", "nobpjs": "bpjs",
	"mess":  "mess",
	"kamar": "kamar", "nokamar": "kamar",
	"nohp": "hp", "hp": "hp", "telepon": "hp", "notelepon": "hp",
	"kontakdarurat": "emg", "emergency": "emg", "darurat": "emg",
	"tglmasuk": "join", "tanggalmasuk": "join", "joindate": "join",
	"tglexp": "exp", "tanggalexp": "exp", "expdate": "exp",
}

var competencyFieldAliases = map[string]string{
	"nik": "nik", "noinduk": "nik",
	"eqclass": "eq", "kelas": "eq", "kompetensi": "eq", "kodekelas": "eq",
	"typeegi": "cls", "tipeegi": "cls", "jeniskompetensi": "cls",
	"jenis":       "cls",
	"masaberlaku": "exp", "exp": "exp", "expiry": "exp",
	"tglexpired": "exp", "tanggalexpired": "exp", "berlakusampai": "exp",
	"nosimper": "simper", "simper": "simper", "simperno": "simper",
}

// ── Baris mentah hasil parse ──────────────────────────────────────────────

// RawEmployeeRow — satu baris sheet "Karyawan" apa adanya (belum
// divalidasi). Row = nomor baris Excel yang dilihat admin.
type RawEmployeeRow struct {
	Row    int
	Fields map[string]string
}

// RawCompetencyRow — satu baris sheet "Kompetensi" apa adanya.
type RawCompetencyRow struct {
	Row    int
	NIK    string
	Eq     string
	Cls    string
	Exp    string
	Simper string
}

// ParsedImportFile — isi berkas sebelum divalidasi terhadap master & DB.
type ParsedImportFile struct {
	Employees    []RawEmployeeRow
	Competencies []RawCompetencyRow
	// KompSheetFound membedakan "sheet Kompetensi tidak ada" (kompetensi
	// karyawan JANGAN disentuh) dari "ada tapi kosong". Tanpa ini sebuah
	// berkas yang hanya memperbarui nomor HP akan menghapus seluruh SIMPER
	// yang sudah diinput manual.
	KompSheetFound bool
}

// ParseEmployeeImportFile membaca kedua sheet. Sheet karyawan dicari
// berdasarkan nama; bila tak ada, sheet PERTAMA dipakai — supaya berkas
// hasil Export lama (sheet "Employees") tetap bisa diimpor.
func ParseEmployeeImportFile(data []byte) (*ParsedImportFile, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("berkas tidak dapat dibuka sebagai Excel: %w", err)
	}
	defer f.Close()

	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("berkas tidak memiliki sheet")
	}

	empSheet := findSheet(sheets, SheetEmployees, "employees", "karyawan", "data karyawan")
	if empSheet == "" {
		empSheet = sheets[0]
	}
	empRows, err := f.GetRows(empSheet)
	if err != nil {
		return nil, fmt.Errorf("sheet %q tidak terbaca: %w", empSheet, err)
	}

	out := &ParsedImportFile{}
	out.Employees, err = parseEmployeeSheet(empRows)
	if err != nil {
		return nil, err
	}

	if kompSheet := findSheet(sheets, SheetCompetencies, "competencies", "simper"); kompSheet != "" {
		out.KompSheetFound = true
		kompRows, kerr := f.GetRows(kompSheet)
		if kerr != nil {
			return nil, fmt.Errorf("sheet %q tidak terbaca: %w", kompSheet, kerr)
		}
		out.Competencies, err = parseCompetencySheet(kompRows)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func findSheet(sheets []string, names ...string) string {
	for _, want := range names {
		for _, s := range sheets {
			if strings.EqualFold(strings.TrimSpace(s), want) {
				return s
			}
		}
	}
	return ""
}

// headerIndex mencari baris header di dalam beberapa baris pertama dan
// memulangkan peta kolom→field. Header tidak dipatok di baris 1: export
// karyawan menaruh judul + tanggal cetak di atasnya, dan berkas buatan
// admin kerap punya baris kosong di awal.
func headerIndex(rows [][]string, aliases map[string]string) (headerRow int, cols map[int]string) {
	limit := len(rows)
	if limit > 15 {
		limit = 15
	}
	for i := 0; i < limit; i++ {
		found := map[int]string{}
		hasNIK := false
		for c, cell := range rows[i] {
			if isNoteHeader(cell) {
				continue
			}
			if field, ok := aliases[canonHeader(cell)]; ok {
				found[c] = field
				if field == "nik" {
					hasNIK = true
				}
			}
		}
		// Kolom NIK adalah kunci setiap baris — sebuah baris tanpa NIK
		// bukan header, ia kebetulan berisi kata yang mirip nama kolom.
		if hasNIK && len(found) >= 2 {
			return i, found
		}
	}
	return -1, nil
}

func parseEmployeeSheet(rows [][]string) ([]RawEmployeeRow, error) {
	hdr, cols := headerIndex(rows, employeeFieldAliases)
	if hdr < 0 {
		return nil, fmt.Errorf(
			"sheet %q tidak punya baris header — minimal kolom NIK dan Nama harus ada",
			SheetEmployees)
	}

	var out []RawEmployeeRow
	for i := hdr + 1; i < len(rows); i++ {
		fields := map[string]string{}
		for c, field := range cols {
			if c < len(rows[i]) {
				fields[field] = strings.TrimSpace(rows[i][c])
			}
		}
		// Baris kosong total dilewati diam-diam: sheet Excel kerap
		// menyimpan ratusan baris kosong di bawah data.
		if isAllEmpty(fields) || isExampleRow(rows[i]) {
			continue
		}
		out = append(out, RawEmployeeRow{Row: i + 1, Fields: fields})
	}
	return out, nil
}

func parseCompetencySheet(rows [][]string) ([]RawCompetencyRow, error) {
	hdr, cols := headerIndex(rows, competencyFieldAliases)
	if hdr < 0 {
		// Sheet ada tapi tanpa header terbaca — diperlakukan kosong, bukan
		// gagal: berkas yang sheet kompetensinya belum diisi tetap boleh
		// dipakai untuk memperbarui data karyawan.
		return nil, nil
	}

	var out []RawCompetencyRow
	for i := hdr + 1; i < len(rows); i++ {
		fields := map[string]string{}
		for c, field := range cols {
			if c < len(rows[i]) {
				fields[field] = strings.TrimSpace(rows[i][c])
			}
		}
		if isAllEmpty(fields) || isExampleRow(rows[i]) {
			continue
		}
		out = append(out, RawCompetencyRow{
			Row:    i + 1,
			NIK:    fields["nik"],
			Eq:     strings.ToUpper(fields["eq"]),
			Cls:    fields["cls"],
			Exp:    fields["exp"],
			Simper: fields["simper"],
		})
	}
	return out, nil
}

func isAllEmpty(fields map[string]string) bool {
	for _, v := range fields {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// ── Tanggal ───────────────────────────────────────────────────────────────

// NormalizeDate memulangkan "YYYY-MM-DD" dari bentuk-bentuk yang biasa
// keluar dari Excel, atau ok=false bila tidak dikenali.
//
// Nilai numerik ditangani karena sel bertipe tanggal dibaca excelize
// sebagai serial number (mis. 46388) bila selnya tidak punya format
// tampilan — kasus yang PASTI muncul pada berkas yang diketik ulang admin.
func NormalizeDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	// Serial Excel (basis 1899-12-30, sistem tanggal 1900).
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 0 && n < 100000 {
		t := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n))
		return t.Format("2006-01-02"), true
	}
	for _, layout := range []string{
		"2006-01-02", "02/01/2006", "02-01-2006", "2006/01/02",
		"01/02/2006", "2 January 2006", "02 Jan 2006", "2006-01-02T15:04:05Z07:00",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	// RFC3339 penuh dari GORM ("2026-12-01T00:00:00Z") — cukup 10 huruf awal.
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// dateOnly memangkas nilai tanggal dari DB (RFC3339) ke YYYY-MM-DD supaya
// pembandingan preview lama-vs-baru tidak menandai baris identik sebagai
// berubah hanya karena bentuk teksnya berbeda.
func dateOnly(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

// ── Template ──────────────────────────────────────────────────────────────

// EGIRef — satu Type EGI beserta kode Eq. Class induknya, untuk sheet
// Referensi template.
type EGIRef struct {
	Type    string
	EqClass string
}

// exampleNIK sengaja bukan NIK yang mungkin dipakai site — kalaupun
// penandanya terhapus, barisnya tetap mudah dikenali di preview.
const exampleNIK = "999999999"

func firstOr(list []string, fallback string) string {
	if len(list) > 0 && strings.TrimSpace(list[0]) != "" {
		return list[0]
	}
	return fallback
}

// GenerateEmployeeImportTemplate menghasilkan berkas template tiga sheet,
// masing-masing berisi SATU baris contoh bertanda ExampleMarker (dilewati
// parser, jadi contoh yang lupa dihapus tidak ikut terimpor).
//
// Template PUNYA sheet Referensi berisi seluruh Type EGI per Eq. Class:
// tanpa itu admin harus menebak ejaan "HD 785 / 777", dan Type EGI yang
// salah ketik tidak akan pernah cocok dengan matcher alokasi otomatis
// (fleet_repo.typeiEgi) — kompetensinya tersimpan tapi tidak berguna.
func GenerateEmployeeImportTemplate(egi []EGIRef, eqClasses [][2]string, depts, positions []string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()

	head, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1F3B57"}},
	})

	writeHeader := func(sheet string, headers []string, widths []float64) {
		for i, h := range headers {
			cell, _ := excelize.CoordinatesToCellName(i+1, 1)
			_ = f.SetCellValue(sheet, cell, h)
			_ = f.SetCellStyle(sheet, cell, cell, head)
			w := 18.0
			if i < len(widths) {
				w = widths[i]
			}
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetColWidth(sheet, col, col, w)
		}
	}

	// Baris contoh: abu-abu miring supaya terbaca sebagai contoh, bukan
	// data. Penandanya di kolom Keterangan yang membuat parser melewatinya.
	sample, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Italic: true, Color: "8A8A8A"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F4F4F4"}},
	})
	note, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Italic: true, Color: "B44A00"},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFF3E0"}},
	})

	// writeExample menulis satu baris contoh di baris 2 plus penandanya di
	// kolom sesudah kolom terakhir.
	writeExample := func(sheet string, headers []string, vals []string) {
		for i, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(i+1, 2)
			_ = f.SetCellValue(sheet, cell, v)
			_ = f.SetCellStyle(sheet, cell, cell, sample)
		}
		noteCol := len(headers) + 1
		hdrCell, _ := excelize.CoordinatesToCellName(noteCol, 1)
		_ = f.SetCellValue(sheet, hdrCell, ExampleNoteHeader)
		_ = f.SetCellStyle(sheet, hdrCell, hdrCell, head)
		noteCell, _ := excelize.CoordinatesToCellName(noteCol, 2)
		_ = f.SetCellValue(sheet, noteCell, ExampleMarker)
		_ = f.SetCellStyle(sheet, noteCell, noteCell, note)
		col, _ := excelize.ColumnNumberToName(noteCol)
		_ = f.SetColWidth(sheet, col, col, 42)
	}

	// Contoh memakai Departemen/Posisi dan Type EGI yang BENAR-BENAR ada di
	// master, bukan karangan: contoh yang isinya ditolak importer justru
	// mengajarkan bentuk yang salah.
	exDept := firstOr(depts, "OPERATION")
	exPos := firstOr(positions, "OPERATOR")

	if _, err := f.NewSheet(SheetEmployees); err != nil {
		return nil, err
	}
	writeHeader(SheetEmployees, EmployeeSheetHeaders, []float64{14, 28, 18, 20, 12, 20, 16, 14, 14, 14, 12, 14, 20, 16, 10, 16, 20, 14, 14})
	writeExample(SheetEmployees, EmployeeSheetHeaders, []string{
		exampleNIK, "BUDI SANTOSO", exDept, exPos, "aktif", "PT UNGGUL",
		"HD 785 / 777", "SIM-0091", "2027-03-01", "SIM B2 UMUM", "FIT",
		"O", "0001234567890", "MESS A", "A-12", "081234567890",
		"SITI (ISTRI) 081298765432", "2024-01-15", "2027-01-14",
	})

	if _, err := f.NewSheet(SheetCompetencies); err != nil {
		return nil, err
	}
	writeHeader(SheetCompetencies, CompetencySheetHeaders, []float64{14, 12, 24, 16, 16})
	exEq, exType := "HD", "HD 785 / 777"
	if len(egi) > 0 {
		exType = egi[0].Type
		exEq = egi[0].EqClass
	}
	writeExample(SheetCompetencies, CompetencySheetHeaders, []string{
		exampleNIK, exEq, exType, "2027-03-01", "SIM-0091",
	})

	if _, err := f.NewSheet(SheetReference); err != nil {
		return nil, err
	}
	_ = f.SetCellValue(SheetReference, "A1", "Eq. Class")
	_ = f.SetCellValue(SheetReference, "B1", "Keterangan")
	_ = f.SetCellValue(SheetReference, "C1", "Type EGI (isi kolom Type EGI persis seperti ini)")
	_ = f.SetCellValue(SheetReference, "E1", "Departemen")
	_ = f.SetCellValue(SheetReference, "F1", "Posisi")
	_ = f.SetCellValue(SheetReference, "G1", "Status")
	for _, c := range []string{"A1", "B1", "C1", "E1", "F1", "G1"} {
		_ = f.SetCellStyle(SheetReference, c, c, head)
	}
	_ = f.SetColWidth(SheetReference, "A", "A", 12)
	_ = f.SetColWidth(SheetReference, "B", "B", 30)
	_ = f.SetColWidth(SheetReference, "C", "C", 26)
	_ = f.SetColWidth(SheetReference, "E", "G", 22)

	// Type EGI dikelompokkan per Eq. Class, urut — dibaca sebagai daftar
	// pasangan yang boleh disalin langsung ke sheet Kompetensi.
	sorted := append([]EGIRef(nil), egi...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].EqClass != sorted[j].EqClass {
			return sorted[i].EqClass < sorted[j].EqClass
		}
		return sorted[i].Type < sorted[j].Type
	})
	desc := map[string]string{}
	for _, ec := range eqClasses {
		desc[ec[0]] = ec[1]
	}
	for i, e := range sorted {
		r := i + 2
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("A%d", r), e.EqClass)
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("B%d", r), desc[e.EqClass])
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("C%d", r), e.Type)
	}
	for i, d := range depts {
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("E%d", i+2), d)
	}
	for i, p := range positions {
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("F%d", i+2), p)
	}
	for i, s := range []string{"aktif", "cuti", "nonaktif"} {
		_ = f.SetCellValue(SheetReference, fmt.Sprintf("G%d", i+2), s)
	}

	f.SetActiveSheet(1)
	_ = f.DeleteSheet("Sheet1")

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
