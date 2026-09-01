package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/xuri/excelize/v2"

	"universev/internal/export"
)

/*
Impor Excel Karyawan + Kompetensi Alat Berat, ujung ke ujung lewat HTTP.

Yang dijaga di sini adalah janji-janji yang tidak terlihat dari unit test
parser: preview BENAR-BENAR tidak menulis, commit menolak berkas bercacat
seluruhnya, kompetensi mendarat di tabelnya, dan Type EGI di luar master
tidak pernah lolos — Type EGI salah ketik tersimpan rapi tapi tidak akan
pernah cocok dengan matcher alokasi otomatis.
*/

// seedEGI mendaftarkan satu Type EGI lewat API master (bukan menyuntik DB
// langsung) supaya test ikut menguji jalur yang dipakai admin.
func seedEGI(t *testing.T, app *fiber.App, token, name, eqClass string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"name": name, "eqClass": eqClass, "active": true,
	})
	req := httptest.NewRequest("POST", "/api/master/egi", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("seed EGI %q: %v", name, err)
	}
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("seed EGI %q: status %d — %s", name, resp.StatusCode, b)
	}
}

// importWorkbook menyusun berkas dua sheet di memori.
func importWorkbook(t *testing.T, empRows, kompRows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	write := func(sheet string, rows [][]string) {
		if _, err := f.NewSheet(sheet); err != nil {
			t.Fatalf("NewSheet: %v", err)
		}
		for r, row := range rows {
			for c, v := range row {
				cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
				_ = f.SetCellValue(sheet, cell, v)
			}
		}
	}
	write(export.SheetEmployees, empRows)
	if kompRows != nil {
		write(export.SheetCompetencies, kompRows)
	}
	_ = f.DeleteSheet("Sheet1")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer: %v", err)
	}
	return buf.Bytes()
}

func postImport(t *testing.T, app *fiber.App, token, path string, xlsx []byte) (int, map[string]any) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "karyawan.xlsx")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(xlsx); err != nil {
		t.Fatalf("write part: %v", err)
	}
	_ = w.Close()

	req := httptest.NewRequest("POST", path, &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 0})
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var env struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	if env.Data == nil {
		env.Data = map[string]any{"_raw": string(raw)}
	}
	return resp.StatusCode, env.Data
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

var importHeader = []string{"NIK", "Nama", "Departemen", "Posisi", "Status"}
var kompHeader = []string{"NIK", "Eq. Class", "Type EGI", "Masa Berlaku", "No. Simper"}

func TestEmployeeImportFlow(t *testing.T) {
	app, token := setupTestApp()
	seedEGI(t, app, token, "HD 785 / 777", "HD")
	seedEGI(t, app, token, "PC 2000", "EX")

	xlsx := importWorkbook(t,
		[][]string{
			importHeader,
			{"503264777", "BUDI SANTOSO", "OPERATION", "OPERATOR", "aktif"},
			// NIK yang sudah ada di seed, nama diubah → baris "updated"
			{"503264133", "ANGEL TEST REVISI", "OPERATION", "OPERATOR", "aktif"},
		},
		[][]string{
			kompHeader,
			{"503264777", "HD", "HD 785 / 777", "2027-03-01", "SIM-0091"},
			{"503264777", "EX", "PC 2000", "2026-11-20", ""},
			{"503264133", "HD", "HD 785 / 777", "2027-06-30", ""},
		},
	)

	// ── Preview tidak boleh menulis apa pun ───────────────────────────
	status, prev := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if got := num(prev["newCount"]); got != 1 {
		t.Errorf("newCount = %d, mau 1", got)
	}
	if got := num(prev["updatedCount"]); got != 1 {
		t.Errorf("updatedCount = %d, mau 1", got)
	}
	if got := num(prev["errorCount"]); got != 0 {
		t.Errorf("errorCount = %d, mau 0 — %v", got, prev["errors"])
	}
	if got := num(prev["kompRowCount"]); got != 3 {
		t.Errorf("kompRowCount = %d, mau 3", got)
	}
	if prev["kompSheetFound"] != true {
		t.Error("kompSheetFound = false padahal sheet Kompetensi ada")
	}

	req := httptest.NewRequest("GET", "/api/employees/503264777", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := app.Test(req)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("preview MENULIS karyawan baru — seharusnya hanya memeriksa")
	}

	// ── Commit ────────────────────────────────────────────────────────
	status, res := postImport(t, app, token, "/api/employees/import", xlsx)
	if status != http.StatusOK {
		t.Fatalf("commit: status %d — %v", status, res)
	}
	if got := num(res["created"]); got != 1 {
		t.Errorf("created = %d, mau 1", got)
	}
	if got := num(res["updated"]); got != 1 {
		t.Errorf("updated = %d, mau 1", got)
	}
	if got := num(res["kompUpdated"]); got != 2 {
		t.Errorf("kompUpdated = %d, mau 2", got)
	}

	// Kompetensi harus benar-benar mendarat, dengan Type EGI kanonik —
	// kolom inilah yang dibaca matcher alokasi otomatis.
	req = httptest.NewRequest("GET", "/api/employees/503264777/competencies", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ = app.Test(req)
	raw, _ := io.ReadAll(resp.Body)
	var kompEnv struct {
		Data []struct {
			Cls string `json:"cls"`
			Eq  string `json:"eq"`
			Exp string `json:"exp"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &kompEnv); err != nil {
		t.Fatalf("baca kompetensi: %v — %s", err, raw)
	}
	if len(kompEnv.Data) != 2 {
		t.Fatalf("kompetensi tersimpan = %d, mau 2 — %s", len(kompEnv.Data), raw)
	}
	seen := map[string]string{}
	for _, k := range kompEnv.Data {
		seen[k.Cls] = k.Eq
	}
	if seen["HD 785 / 777"] != "HD" || seen["PC 2000"] != "EX" {
		t.Errorf("kompetensi = %#v — Eq. Class harus terisi dari master", seen)
	}

	// ── Impor ulang berkas yang sama: tidak ada yang berubah ──────────
	status, prev2 := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview ulang: status %d", status)
	}
	if got := num(prev2["unchangedCount"]); got != 2 {
		t.Errorf("unchangedCount = %d, mau 2 — impor idempoten", got)
	}
	if got := num(prev2["newCount"]) + num(prev2["updatedCount"]); got != 0 {
		t.Errorf("new+updated = %d, mau 0 pada impor ulang", got)
	}
}

// Kasus paling lazim di lapangan: karyawan SUDAH ada di DB dengan data
// yang sama persis, hanya kompetensi/kode SIMPER-nya yang masih kosong.
// Baris karyawannya "tidak berubah", tapi impornya JELAS punya pekerjaan —
// dan layar memakai hitungan ini untuk menyalakan tombol Import.
func TestEmployeeImportFillsCompetencyForUnchangedEmployee(t *testing.T) {
	app, token := setupTestApp()
	seedEGI(t, app, token, "HD 785 / 777", "HD")

	// Karyawan dibuat lewat API supaya nilainya sudah melewati normalisasi
	// yang sama dengan impor (UpperTrim) — kalau tidak, beda kapitalisasi
	// saja sudah membuat barisnya terhitung "diperbarui" dan test ini
	// menguji hal yang berbeda dari maksudnya.
	body, _ := json.Marshal(map[string]string{
		"nik": "503264781", "name": "SITI AMINAH",
		"dept": "OPERATION", "pos": "OPERATOR", "status": "aktif",
	})
	req0 := httptest.NewRequest("POST", "/api/employees/", bytes.NewReader(body))
	req0.Header.Set("Authorization", "Bearer "+token)
	req0.Header.Set("Content-Type", "application/json")
	resp0, _ := app.Test(req0)
	if resp0.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp0.Body)
		t.Fatalf("seed karyawan: status %d — %s", resp0.StatusCode, b)
	}

	// Kompetensinya masih kosong; berkas hanya mengisinya.
	xlsx := importWorkbook(t,
		[][]string{importHeader, {"503264781", "SITI AMINAH", "OPERATION", "OPERATOR", "aktif"}},
		[][]string{kompHeader, {"503264781", "HD", "HD 785 / 777", "2027-03-01", "SIM-0091"}},
	)

	status, prev := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if got := num(prev["updatedCount"]); got != 0 {
		t.Errorf("updatedCount = %d, mau 0 — data karyawannya memang sama", got)
	}
	if got := num(prev["unchangedCount"]); got != 1 {
		t.Errorf("unchangedCount = %d, mau 1", got)
	}
	if got := num(prev["kompChangedCount"]); got != 1 {
		t.Fatalf("kompChangedCount = %d, mau 1 — tombol Import akan mati padahal ada kompetensi baru", got)
	}

	status, res := postImport(t, app, token, "/api/employees/import", xlsx)
	if status != http.StatusOK {
		t.Fatalf("commit: status %d — %v", status, res)
	}
	if got := num(res["kompUpdated"]); got != 1 {
		t.Errorf("kompUpdated = %d, mau 1", got)
	}

	req := httptest.NewRequest("GET", "/api/employees/503264781/competencies", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := app.Test(req)
	raw, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(raw, []byte("HD 785 / 777")) {
		t.Errorf("kompetensi tidak tersimpan — %s", raw)
	}

	// Impor ulang berkas yang sama: kompetensinya kini identik, jadi tidak
	// ada lagi yang perlu ditulis — hapus-lalu-tulis baris yang sama hanya
	// membuang id baris dan mengaburkan arti hitungan di layar.
	status, prev2 := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview ulang: status %d", status)
	}
	if got := num(prev2["kompChangedCount"]); got != 0 {
		t.Errorf("kompChangedCount = %d pada impor ulang, mau 0", got)
	}
	status, res2 := postImport(t, app, token, "/api/employees/import", xlsx)
	if status != http.StatusOK {
		t.Fatalf("commit ulang: status %d", status)
	}
	if got := num(res2["kompUpdated"]); got != 0 {
		t.Errorf("kompUpdated = %d pada impor ulang, mau 0", got)
	}
}

func TestEmployeeImportRejectsUnknownEGI(t *testing.T) {
	app, token := setupTestApp()
	seedEGI(t, app, token, "HD 785 / 777", "HD")

	xlsx := importWorkbook(t,
		[][]string{importHeader, {"503264778", "SITI", "OPERATION", "OPERATOR", "aktif"}},
		[][]string{kompHeader, {"503264778", "HD", "HD785/777 ", "2027-03-01", ""}},
	)
	// Ejaan di atas berbeda dari master; parser TIDAK boleh menerimanya
	// diam-diam, karena class_name itulah yang dicocokkan saat alokasi.
	status, prev := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d", status)
	}
	if num(prev["errorCount"]) == 0 {
		t.Fatal("Type EGI di luar master lolos preview")
	}

	// Berkas bercacat ditolak UTUH — sebagian masuk sebagian tidak adalah
	// keadaan yang tidak bisa ditelusuri admin dari layar mana pun.
	status, _ = postImport(t, app, token, "/api/employees/import", xlsx)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("commit berkas bercacat: status %d, mau 422", status)
	}
	req := httptest.NewRequest("GET", "/api/employees/503264778", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := app.Test(req)
	if resp.StatusCode == http.StatusOK {
		t.Error("commit yang ditolak tetap menulis karyawan")
	}
}

// Departemen adalah daftar terkontrol: karyawan BARU dengan departemen tak
// dikenal ditahan ke Pending Registrasi, bukan dibuat.
func TestEmployeeImportUnknownDeptGoesPending(t *testing.T) {
	app, token := setupTestApp()

	xlsx := importWorkbook(t,
		[][]string{importHeader, {"503264779", "JOKO", "PRODUKSI SALAH", "OPERATOR", "aktif"}},
		nil,
	)
	status, prev := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if got := num(prev["pendingCount"]); got != 1 {
		t.Errorf("pendingCount = %d, mau 1", got)
	}
	if got := num(prev["errorCount"]); got != 0 {
		t.Errorf("errorCount = %d — departemen tak dikenal hanya peringatan", got)
	}
	// Berkas tanpa sheet Kompetensi harus dikenali sebagai "jangan sentuh
	// SIMPER", bukan "kosongkan SIMPER".
	if prev["kompSheetFound"] != false {
		t.Error("kompSheetFound = true padahal sheet Kompetensi tidak ada")
	}

	status, res := postImport(t, app, token, "/api/employees/import", xlsx)
	if status != http.StatusOK {
		t.Fatalf("commit: status %d — %v", status, res)
	}
	if num(res["created"]) != 0 || num(res["pending"]) != 1 {
		t.Errorf("created=%d pending=%d, mau 0/1", num(res["created"]), num(res["pending"]))
	}

	req := httptest.NewRequest("GET", "/api/employees/pending", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := app.Test(req)
	raw, _ := io.ReadAll(resp.Body)
	if !bytes.Contains(raw, []byte("503264779")) {
		t.Errorf("baris tidak masuk Pending Registrasi — %s", raw)
	}
}

// Kompetensi untuk NIK yang ditahan ke Pending Registrasi harus DITOLAK di
// preview, bukan ditampilkan lalu dibuang diam-diam saat commit: karyawannya
// belum ada, jadi tidak ada baris induk untuk digantung.
func TestEmployeeImportPendingNIKCannotCarryCompetency(t *testing.T) {
	app, token := setupTestApp()
	seedEGI(t, app, token, "HD 785 / 777", "HD")

	xlsx := importWorkbook(t,
		[][]string{importHeader, {"503264780", "RUDI", "DEPT TIDAK ADA", "OPERATOR", "aktif"}},
		[][]string{kompHeader, {"503264780", "HD", "HD 785 / 777", "2027-03-01", ""}},
	)
	status, prev := postImport(t, app, token, "/api/employees/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if num(prev["errorCount"]) == 0 {
		t.Fatal("kompetensi untuk NIK pending lolos preview")
	}
	if got := num(prev["kompRowCount"]); got != 0 {
		t.Errorf("kompRowCount = %d, mau 0", got)
	}
}

func TestEmployeeImportTemplateDownloads(t *testing.T) {
	app, token := setupTestApp()
	seedEGI(t, app, token, "HD 785 / 777", "HD")

	req := httptest.NewRequest("GET", "/api/employees/import/template", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("GET template: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, mau 200", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)

	// Template yang diunduh harus bisa dibaca balik oleh parser-nya
	// sendiri, atau berkas yang admin isi akan ditolak "tanpa header".
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("template bukan xlsx yang sah: %v", err)
	}
	defer f.Close()
	rows, _ := f.GetRows(export.SheetReference)
	if len(rows) < 2 {
		t.Fatal("sheet Referensi kosong — admin tidak punya acuan ejaan Type EGI")
	}
	found := false
	for _, r := range rows {
		if len(r) >= 3 && r[2] == "HD 785 / 777" {
			found = true
		}
	}
	if !found {
		t.Error("Type EGI dari master tidak muncul di sheet Referensi")
	}

	// Template yang BENAR-BENAR dilayani endpoint harus membawa baris
	// contohnya. Test generator saja tidak cukup: yang diunduh admin adalah
	// hasil endpoint ini, dan itulah yang dilaporkan kosong.
	empRows, _ := f.GetRows(export.SheetEmployees)
	if len(empRows) < 2 || empRows[1][1] != "BUDI SANTOSO" {
		t.Errorf("baris contoh sheet Karyawan tidak terkirim: %v", empRows)
	}
	kompRows, _ := f.GetRows(export.SheetCompetencies)
	if len(kompRows) < 2 || kompRows[1][0] != "999999999" {
		t.Errorf("baris contoh sheet Kompetensi tidak terkirim: %v", kompRows)
	}

	// Template dibangkitkan ulang tiap unduh karena isinya mengikuti master;
	// respons yang boleh disimpan cache akan menyajikan master basi.
	if cc := resp.Header.Get("Cache-Control"); cc == "" {
		t.Error("template tanpa Cache-Control — browser bisa menyajikan versi lama")
	}
}
