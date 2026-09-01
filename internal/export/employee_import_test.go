package export

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"

	"universev/internal/model"
)

// buildWorkbook menyusun xlsx di memori dari peta sheet→baris.
func buildWorkbook(t *testing.T, sheets map[string][][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for name, rows := range sheets {
		if _, err := f.NewSheet(name); err != nil {
			t.Fatalf("NewSheet(%s): %v", name, err)
		}
		for r, row := range rows {
			for c, v := range row {
				cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
				_ = f.SetCellValue(name, cell, v)
			}
		}
	}
	_ = f.DeleteSheet("Sheet1")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer: %v", err)
	}
	return buf.Bytes()
}

func TestParseEmployeeImportFile_ReadsBothSheets(t *testing.T) {
	data := buildWorkbook(t, map[string][][]string{
		SheetEmployees: {
			{"NIK", "Nama", "Departemen", "Posisi", "Status"},
			{"503264133", "BUDI SANTOSO", "PRODUCTION", "OPERATOR", "aktif"},
			{"", "", "", "", ""}, // baris kosong harus dilewati diam-diam
			{"504112900", "SITI AMINAH", "PRODUCTION", "OPERATOR", "aktif"},
		},
		SheetCompetencies: {
			{"NIK", "Eq. Class", "Type EGI", "Masa Berlaku", "No. Simper"},
			{"503264133", "HD", "HD 785 / 777", "2027-03-01", "SIM-0091"},
			{"503264133", "EX", "PC 2000", "2026-11-20", ""},
		},
	})

	got, err := ParseEmployeeImportFile(data)
	if err != nil {
		t.Fatalf("ParseEmployeeImportFile: %v", err)
	}
	if len(got.Employees) != 2 {
		t.Fatalf("employees = %d, mau 2 (baris kosong tidak boleh ikut)", len(got.Employees))
	}
	if !got.KompSheetFound {
		t.Fatal("KompSheetFound = false, padahal sheet Kompetensi ada")
	}
	if len(got.Competencies) != 2 {
		t.Fatalf("competencies = %d, mau 2", len(got.Competencies))
	}
	// Nomor baris harus nomor Excel yang dilihat admin, bukan indeks slice:
	// pesan error yang menyebut baris salah tidak bisa ditindaklanjuti.
	if got.Employees[1].Row != 4 {
		t.Errorf("baris karyawan kedua = %d, mau 4", got.Employees[1].Row)
	}
	if got.Employees[0].Fields["name"] != "BUDI SANTOSO" {
		t.Errorf("nama = %q", got.Employees[0].Fields["name"])
	}
	if got.Competencies[0].Cls != "HD 785 / 777" {
		t.Errorf("Type EGI = %q", got.Competencies[0].Cls)
	}
}

// Kolom dibaca berdasarkan NAMA: berkas dengan urutan kolom berbeda dan
// ejaan header berbeda tetap harus terbaca, atau setiap perubahan template
// akan mematikan berkas yang sudah beredar.
func TestParseEmployeeImportFile_ColumnOrderIndependent(t *testing.T) {
	data := buildWorkbook(t, map[string][][]string{
		SheetEmployees: {
			{"DATA KARYAWAN — cetakan sistem"}, // baris judul di atas header
			{},
			{"Nama Karyawan", "No. HP", "NIK", "Bagian"},
			{"BUDI", "0812345", "503264133", "PRODUCTION"},
		},
	})
	got, err := ParseEmployeeImportFile(data)
	if err != nil {
		t.Fatalf("ParseEmployeeImportFile: %v", err)
	}
	if len(got.Employees) != 1 {
		t.Fatalf("employees = %d, mau 1", len(got.Employees))
	}
	f := got.Employees[0].Fields
	if f["nik"] != "503264133" || f["name"] != "BUDI" || f["hp"] != "0812345" || f["dept"] != "PRODUCTION" {
		t.Errorf("fields = %#v", f)
	}
	if got.KompSheetFound {
		t.Error("KompSheetFound = true padahal sheet Kompetensi tidak ada — kompetensi lama akan terhapus")
	}
}

func TestParseEmployeeImportFile_NoHeaderIsAnError(t *testing.T) {
	data := buildWorkbook(t, map[string][][]string{
		SheetEmployees: {{"503264133", "BUDI"}},
	})
	if _, err := ParseEmployeeImportFile(data); err == nil {
		t.Fatal("berkas tanpa baris header seharusnya ditolak")
	}
}

func TestNormalizeDate(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"2027-03-01", "2027-03-01", true},
		{"01/03/2027", "2027-03-01", true},
		{"2027-03-01T00:00:00Z", "2027-03-01", true},
		{"46447", "2027-03-01", true}, // serial Excel (basis 1899-12-30)
		{"", "", false},
		{"segera", "", false},
	}
	for _, c := range cases {
		got, ok := NormalizeDate(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("NormalizeDate(%q) = %q,%v — mau %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// Export harus bisa diimpor balik: itu jalur kerja admin (unduh, perbaiki
// masa berlaku, unggah lagi), dan satu-satunya yang menjamin kedua sisi
// tetap sepakat soal nama kolom.
func TestGenerateEmployeeExcel_RoundTrips(t *testing.T) {
	emps := []model.Employee{{
		NIK: "503264133", Name: "BUDI SANTOSO", Dept: "PRODUCTION",
		Pos: "OPERATOR", Status: "aktif", HP: "0812345",
		Join: "2024-01-15T00:00:00Z",
		Komp: []model.Competency{
			{Class: "HD 785 / 777", Eq: "HD", Simper: "SIM-0091", Exp: "2027-03-01T00:00:00Z"},
		},
	}}

	data, err := GenerateEmployeeExcel(emps)
	if err != nil {
		t.Fatalf("GenerateEmployeeExcel: %v", err)
	}
	parsed, err := ParseEmployeeImportFile(data)
	if err != nil {
		t.Fatalf("parse hasil export: %v", err)
	}
	if len(parsed.Employees) != 1 || len(parsed.Competencies) != 1 {
		t.Fatalf("emp=%d komp=%d, mau 1/1", len(parsed.Employees), len(parsed.Competencies))
	}
	f := parsed.Employees[0].Fields
	if f["nik"] != "503264133" || f["dept"] != "PRODUCTION" {
		t.Errorf("fields = %#v", f)
	}
	// Tanggal harus keluar sudah terpangkas, bukan RFC3339 penuh.
	if f["join"] != "2024-01-15" {
		t.Errorf("Tgl Masuk = %q, mau 2024-01-15", f["join"])
	}
	k := parsed.Competencies[0]
	if k.NIK != "503264133" || k.Cls != "HD 785 / 777" || k.Exp != "2027-03-01" || k.Eq != "HD" {
		t.Errorf("kompetensi = %#v", k)
	}
}

// Baris contoh di template HARUS dilewati parser: admin yang lupa
// menghapusnya jangan sampai mengimpor "BUDI SANTOSO" sebagai karyawan
// sungguhan.
func TestGenerateEmployeeImportTemplate_ExampleRowIsSkipped(t *testing.T) {
	data, err := GenerateEmployeeImportTemplate(
		[]EGIRef{{Type: "HD 785 / 777", EqClass: "HD"}},
		[][2]string{{"HD", "Heavy Dump Truck"}},
		[]string{"PRODUCTION"}, []string{"OPERATOR"},
	)
	if err != nil {
		t.Fatalf("GenerateEmployeeImportTemplate: %v", err)
	}

	// Contohnya memang ada dan terbaca manusia di kedua sheet.
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	rows, _ := f.GetRows(SheetEmployees)
	if len(rows) < 2 || rows[1][1] != "BUDI SANTOSO" {
		t.Errorf("baris contoh sheet Karyawan tidak ada: %v", rows)
	}
	kRows, _ := f.GetRows(SheetCompetencies)
	if len(kRows) < 2 || kRows[1][2] != "HD 785 / 777" {
		t.Errorf("baris contoh sheet Kompetensi tidak ada: %v", kRows)
	}
	_ = f.Close()

	// ...tapi parser tidak melihatnya sama sekali.
	parsed, err := ParseEmployeeImportFile(data)
	if err != nil {
		t.Fatalf("parse template: %v", err)
	}
	if len(parsed.Employees) != 0 {
		t.Errorf("baris contoh ikut terbaca sebagai karyawan: %#v", parsed.Employees)
	}
	if len(parsed.Competencies) != 0 {
		t.Errorf("baris contoh ikut terbaca sebagai kompetensi: %#v", parsed.Competencies)
	}
}

// Penanda contoh melewatkan barisnya di mana pun ia berada — admin yang
// menyalin baris contoh ke bawah tetap aman sampai penandanya dihapus.
func TestParseEmployeeImportFile_SkipsMarkedExampleRows(t *testing.T) {
	data := buildWorkbook(t, map[string][][]string{
		SheetEmployees: {
			{"NIK", "Nama", "Departemen", "Keterangan"},
			{"999999999", "BUDI SANTOSO", "OPERATION", ExampleMarker},
			{"503264133", "SITI AMINAH", "OPERATION", ""},
		},
	})
	parsed, err := ParseEmployeeImportFile(data)
	if err != nil {
		t.Fatalf("ParseEmployeeImportFile: %v", err)
	}
	if len(parsed.Employees) != 1 {
		t.Fatalf("employees = %d, mau 1 (baris bertanda contoh harus dilewati)", len(parsed.Employees))
	}
	if got := parsed.Employees[0].Fields["nik"]; got != "503264133" {
		t.Errorf("NIK terbaca = %q, mau 503264133", got)
	}
}

func TestGenerateEmployeeImportTemplate_HasThreeSheets(t *testing.T) {
	data, err := GenerateEmployeeImportTemplate(
		[]EGIRef{{Type: "HD 785 / 777", EqClass: "HD"}, {Type: "PC 2000", EqClass: "EX"}},
		[][2]string{{"HD", "Heavy Dump Truck"}, {"EX", "Excavator"}},
		[]string{"PRODUCTION"}, []string{"OPERATOR"},
	)
	if err != nil {
		t.Fatalf("GenerateEmployeeImportTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()
	for _, want := range []string{SheetEmployees, SheetCompetencies, SheetReference} {
		if idx, _ := f.GetSheetIndex(want); idx < 0 {
			t.Errorf("sheet %q tidak ada di template", want)
		}
	}
	// Template kosong tetap harus punya header yang dikenali parser —
	// kalau tidak, berkas yang admin isi akan ditolak sebagai "tanpa header".
	rows, _ := f.GetRows(SheetEmployees)
	if len(rows) == 0 || rows[0][0] != "NIK" {
		t.Errorf("header sheet Karyawan = %v", rows)
	}
}
