package export

// Kop bermerek template roster (1 Sep 2026): logo UNGGUL tertanam, nama
// perusahaan, dan "Tanggal download template: … | UNIVERSE"; kolom hari
// mengikuti jumlah hari bulan; dan yang terpenting — hasilnya tetap bisa
// diparse balik oleh parser impor (deteksi baris ber-sel A "NIK").

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"universev/internal/model"
)

func genRoster(t *testing.T, key string) *excelize.File {
	t.Helper()
	rows := []model.RosterExportRow{{
		NIK: "503264133", Name: "ANGEL TEST", Dept: "OPERATION", Pos: "OPERATOR",
		Schedules: map[int]string{1: "D", 15: "N", 30: "OFF"},
	}}
	data, err := GenerateRosterExcel(key, "2026-09", "OPERATION", rows)
	if err != nil {
		t.Fatalf("GenerateRosterExcel: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open generated xlsx: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestRosterTemplateBrandHeader(t *testing.T) {
	f := genRoster(t, "template")
	sheet := f.GetSheetList()[0]

	pics, err := f.GetPictures(sheet, "A1")
	if err != nil || len(pics) == 0 {
		t.Fatalf("logo tidak tertanam di A1 (err=%v, n=%d)", err, len(pics))
	}
	if e2, _ := f.GetCellValue(sheet, "E2"); e2 != "PT Unggul Dinamika Utama" {
		t.Fatalf("E2 = %q, harus nama perusahaan", e2)
	}
	e3, _ := f.GetCellValue(sheet, "E3")
	if !strings.HasPrefix(e3, "Tanggal download template: ") ||
		!strings.Contains(e3, "WITA | UNIVERSE") {
		t.Fatalf("meta E3 = %q, harus 'Tanggal download template: … WITA | UNIVERSE …'", e3)
	}
	if e1, _ := f.GetCellValue(sheet, "E1"); !strings.Contains(e1, "TEMPLATE ROSTER OPERATION") ||
		!strings.Contains(e1, "September 2026") {
		t.Fatalf("judul E1 = %q", e1)
	}

	// September = 30 hari: kolom hari terakhir "30" (kolom AH), tanpa "31"
	if h, _ := f.GetCellValue(sheet, "AH5"); h != "30" {
		t.Fatalf("header hari terakhir = %q, harus 30", h)
	}
	if extra, _ := f.GetCellValue(sheet, "AI5"); extra != "" {
		t.Fatalf("ada kolom hari ke-31 (%q) di bulan 30 hari", extra)
	}
}

func TestRosterExportMetaLine(t *testing.T) {
	f := genRoster(t, "export")
	sheet := f.GetSheetList()[0]
	e3, _ := f.GetCellValue(sheet, "E3")
	if !strings.HasPrefix(e3, "Tanggal unduh: ") {
		t.Fatalf("meta laporan = %q, harus 'Tanggal unduh: …'", e3)
	}
	if e1, _ := f.GetCellValue(sheet, "E1"); !strings.Contains(e1, "LAPORAN ROSTER") {
		t.Fatalf("judul laporan = %q", e1)
	}
}

// Regresi terpenting: file bermerek tetap terbaca parser impor — lewat
// ParseRosterWithValidation (bukan ParseRosterExcel saja) supaya kegagalan
// deteksi baris header "NIK" ketahuan: bila deteksi rusak, baris header
// bocor jadi "data" (Preview bertambah, muncul error ber-NIK "NIK") dan
// UploadRoster produksi menolak semua submit (temuan review 1 Sep).
func TestRosterTemplateRoundTrip(t *testing.T) {
	rows := []model.RosterExportRow{{
		NIK: "503264133", Name: "ANGEL TEST", Dept: "OPERATION", Pos: "OPERATOR",
		Schedules: map[int]string{1: "D", 15: "N"},
	}}
	data, err := GenerateRosterExcel("template", "2026-09", "OPERATION", rows)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	schedules, val, err := ParseRosterWithValidation(bytes.NewReader(data), "2026-09", nil)
	if err != nil {
		t.Fatalf("parse balik: %v", err)
	}
	got := map[string]string{}
	for _, s := range schedules {
		if s.EmployeeNIK == "503264133" {
			got[s.ScheduleDate] = s.ShiftCode
		}
	}
	if got["2026-09-01"] != "D" || got["2026-09-15"] != "N" {
		t.Fatalf("jadwal tidak selamat lewat kop bermerek: %v", got)
	}
	if len(val.Preview) != 1 {
		t.Fatalf("Preview = %d baris, harus 1 — baris kop/header bocor sebagai data", len(val.Preview))
	}
	for _, e := range val.Errors {
		if strings.EqualFold(e.NIK, "NIK") {
			t.Fatalf("baris header ikut diproses sebagai data: %+v", e)
		}
	}
}

// Template yang di-save-as CSV oleh tool pemangkas trailing-empty punya
// jumlah field berbeda per baris (kop E1-E3 pendek, data panjang) — parser
// CSV tidak boleh ErrFieldCount (FieldsPerRecord = -1).
func TestRosterCSVRagged(t *testing.T) {
	csvData := strings.Join([]string{
		",,,,TEMPLATE ROSTER OPERATION",
		",,,,PT Unggul Dinamika Utama",
		",,,,Tanggal download template: 01 Sep 2026 | UNIVERSE",
		"",
		"NIK,Nama Karyawan,Departemen,Posisi,01,02",
		"503264133,ANGEL TEST,OPERATION,OPERATOR,D,N",
	}, "\n")
	schedules, val, err := ParseRosterWithValidation(
		bytes.NewReader([]byte(csvData)), "2026-09", nil)
	if err != nil {
		t.Fatalf("CSV ragged gagal parse: %v", err)
	}
	if len(val.Preview) != 1 {
		t.Fatalf("Preview = %d, harus 1", len(val.Preview))
	}
	got := map[string]string{}
	for _, s := range schedules {
		got[s.ScheduleDate] = s.ShiftCode
	}
	if got["2026-09-01"] != "D" || got["2026-09-02"] != "N" {
		t.Fatalf("jadwal CSV tidak terbaca: %v", got)
	}
}
