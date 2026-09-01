package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xuri/excelize/v2"

	"universev/internal/export"
)

/*
Impor Excel Master Data — Eq. Class & Type EGI, ujung ke ujung lewat HTTP.

Yang dijaga: preview tidak menulis, entri yang SUDAH ADA diperbarui alih-alih
gagal diam-diam seperti importir generik lama, kolom Aktif berbahasa
Indonesia tidak diam-diam menonaktifkan entri, dan Type EGI tidak bisa
menyebut Eq. Class yang tidak ada — kelas salah ketik membuat typenya
lenyap dari cascade di form Unit maupun form Karyawan.
*/

func masterWorkbook(t *testing.T, sheet string, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if _, err := f.NewSheet(sheet); err != nil {
		t.Fatalf("NewSheet: %v", err)
	}
	for r, row := range rows {
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			_ = f.SetCellValue(sheet, cell, v)
		}
	}
	_ = f.DeleteSheet("Sheet1")
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer: %v", err)
	}
	return buf.Bytes()
}

func TestMasterImportEqClassFlow(t *testing.T) {
	app, token := setupTestApp()

	xlsx := masterWorkbook(t, export.SheetEqClass, [][]string{
		export.EqClassSheetHeaders,
		{"HD", "Heavy Dump Truck (60-100 t)", "Ya"},
		{"EX", "Excavator", "Ya"},
		// Kolom Aktif berbahasa Indonesia harus terbaca — importir lama
		// hanya menerima "true" dan diam-diam menonaktifkan sisanya.
		{"SPARE", "Cadangan", "Tidak"},
	})

	status, prev := postImport(t, app, token, "/api/master/eqclass/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if got := num(prev["newCount"]); got != 3 {
		t.Errorf("newCount = %d, mau 3", got)
	}
	if got := num(prev["errorCount"]); got != 0 {
		t.Errorf("errorCount = %d — %v", got, prev["errors"])
	}

	// Preview tidak boleh menulis.
	req := httptest.NewRequest("GET", "/api/master/eqclass", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ := app.Test(req)
	raw, _ := io.ReadAll(resp.Body)
	if bytes.Contains(raw, []byte(`"HD"`)) {
		t.Fatal("preview MENULIS entri master — seharusnya hanya memeriksa")
	}

	status, res := postImport(t, app, token, "/api/master/eqclass/import", xlsx)
	if status != http.StatusOK {
		t.Fatalf("commit: status %d — %v", status, res)
	}
	if got := num(res["created"]); got != 3 {
		t.Errorf("created = %d, mau 3", got)
	}

	req = httptest.NewRequest("GET", "/api/master/eqclass", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ = app.Test(req)
	raw, _ = io.ReadAll(resp.Body)
	var list struct {
		Data struct {
			Entries []struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Active      bool   `json:"active"`
			} `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("baca master: %v — %s", err, raw)
	}
	got := map[string]bool{}
	for _, e := range list.Data.Entries {
		got[e.Name] = e.Active
	}
	if len(got) != 3 {
		t.Fatalf("entri tersimpan = %d, mau 3 — %s", len(got), raw)
	}
	if !got["HD"] || !got["EX"] {
		t.Errorf(`"Ya" harus terbaca aktif — %#v`, got)
	}
	if got["SPARE"] {
		t.Errorf(`"Tidak" harus terbaca nonaktif — %#v`, got)
	}

	// ── Impor ulang: tidak ada yang berubah ───────────────────────────
	status, prev2 := postImport(t, app, token, "/api/master/eqclass/import/preview", xlsx)
	if status != http.StatusOK {
		t.Fatalf("preview ulang: status %d", status)
	}
	if n := num(prev2["unchangedCount"]); n != 3 {
		t.Errorf("unchangedCount = %d, mau 3 — impor idempoten", n)
	}

	// ── Entri yang SUDAH ADA harus diperbarui, bukan gagal diam-diam ──
	upd := masterWorkbook(t, export.SheetEqClass, [][]string{
		export.EqClassSheetHeaders,
		{"HD", "Heavy Dump Truck (revisi)", "Ya"},
	})
	status, prev3 := postImport(t, app, token, "/api/master/eqclass/import/preview", upd)
	if status != http.StatusOK {
		t.Fatalf("preview update: status %d", status)
	}
	if n := num(prev3["updatedCount"]); n != 1 {
		t.Fatalf("updatedCount = %d, mau 1 — importir lama malah melewatinya", n)
	}
	status, res3 := postImport(t, app, token, "/api/master/eqclass/import", upd)
	if status != http.StatusOK {
		t.Fatalf("commit update: status %d — %v", status, res3)
	}
	if n := num(res3["updated"]); n != 1 {
		t.Errorf("updated = %d, mau 1", n)
	}
	req = httptest.NewRequest("GET", "/api/master/eqclass", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ = app.Test(req)
	raw, _ = io.ReadAll(resp.Body)
	if !bytes.Contains(raw, []byte("Heavy Dump Truck (revisi)")) {
		t.Errorf("keterangan tidak ikut diperbarui — %s", raw)
	}
}

func TestMasterImportEGIRequiresKnownEqClass(t *testing.T) {
	app, token := setupTestApp()

	// Eq. Class disiapkan lebih dulu — urutan yang memang diminta pesan
	// error bila dibalik.
	eq := masterWorkbook(t, export.SheetEqClass, [][]string{
		export.EqClassSheetHeaders, {"HD", "Heavy Dump Truck", "Ya"},
	})
	if status, res := postImport(t, app, token, "/api/master/eqclass/import", eq); status != http.StatusOK {
		t.Fatalf("seed eqclass: status %d — %v", status, res)
	}

	bad := masterWorkbook(t, export.SheetEGIType, [][]string{
		export.EGISheetHeaders,
		{"HD", "HD 785 / 777", "Ya"},
		{"HDX", "HD 465 / 773", "Ya"}, // kelas tidak ada
	})
	status, prev := postImport(t, app, token, "/api/master/egi/import/preview", bad)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev)
	}
	if num(prev["errorCount"]) == 0 {
		t.Fatal("Eq. Class tak dikenal lolos preview")
	}
	if status, _ = postImport(t, app, token, "/api/master/egi/import", bad); status != http.StatusUnprocessableEntity {
		t.Fatalf("commit berkas bercacat: status %d, mau 422", status)
	}

	// Berkas yang benar: kelas kosong SAH (mis. SPARE) tapi diperingatkan.
	ok := masterWorkbook(t, export.SheetEGIType, [][]string{
		export.EGISheetHeaders,
		{"HD", "HD 785 / 777", "Ya"},
		{"", "SPARE", "Ya"},
	})
	status, prev2 := postImport(t, app, token, "/api/master/egi/import/preview", ok)
	if status != http.StatusOK {
		t.Fatalf("preview: status %d — %v", status, prev2)
	}
	if n := num(prev2["errorCount"]); n != 0 {
		t.Fatalf("errorCount = %d — Eq. Class kosong harus sah: %v", n, prev2["errors"])
	}
	warns, _ := prev2["warnings"].([]any)
	if len(warns) != 1 {
		t.Errorf("peringatan = %d, mau 1 (Type EGI tanpa kelas)", len(warns))
	}
	status, res := postImport(t, app, token, "/api/master/egi/import", ok)
	if status != http.StatusOK {
		t.Fatalf("commit: status %d — %v", status, res)
	}
	if n := num(res["created"]); n != 2 {
		t.Errorf("created = %d, mau 2", n)
	}
}

func TestMasterImportTemplateDownloads(t *testing.T) {
	app, token := setupTestApp()
	eq := masterWorkbook(t, export.SheetEqClass, [][]string{
		export.EqClassSheetHeaders, {"HD", "Heavy Dump Truck", "Ya"},
	})
	if status, _ := postImport(t, app, token, "/api/master/eqclass/import", eq); status != http.StatusOK {
		t.Fatal("seed eqclass gagal")
	}

	req := httptest.NewRequest("GET", "/api/master/egi/import/template", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("GET template: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, mau 200", resp.StatusCode)
	}
	raw, _ := io.ReadAll(resp.Body)
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("template bukan xlsx yang sah: %v", err)
	}
	defer f.Close()

	// Kode Eq. Class yang sah harus ikut: impor Type EGI menolak kelas tak
	// dikenal, jadi tanpa daftar ini admin menebak ejaan.
	ref, _ := f.GetRows(export.SheetReference)
	found := false
	for _, r := range ref {
		if len(r) > 0 && r[0] == "HD" {
			found = true
		}
	}
	if !found {
		t.Errorf("Eq. Class dari master tidak muncul di sheet Referensi: %v", ref)
	}

	// Baris contohnya ada, dan parser melewatinya.
	rows, _ := f.GetRows(export.SheetEGIType)
	if len(rows) < 2 || rows[1][1] != "HD 785 / 777" {
		t.Errorf("baris contoh tidak terkirim: %v", rows)
	}
	parsed, err := export.ParseMasterImportFile("egi", raw)
	if err != nil {
		t.Fatalf("parse template: %v", err)
	}
	if len(parsed) != 0 {
		t.Errorf("baris contoh ikut terbaca: %#v", parsed)
	}

	// Kategori tanpa impor terpandu harus menolak dengan jelas, bukan
	// mengirim berkas kosong yang membingungkan.
	req = httptest.NewRequest("GET", "/api/master/mess/import/template", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ = app.Test(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("template kategori tak didukung: status %d, mau 400", resp.StatusCode)
	}
}
