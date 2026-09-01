package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
)

func TestEmployeesEndpoints(t *testing.T) {
	app, token := setupTestApp()

	t.Run("GET /api/employees", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/employees/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/employees/:nik", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/employees/503264133", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	// Departemen wajib TERDAFTAR di auth_form_options (ensureDeptPos) —
	// body tanpa dept/pos ditolak 422 sejak validasi itu ada.
	t.Run("POST /api/employees", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"nik": "503264999", "name": "Test Employee",
			"dept": "OPERATION", "pos": "OPERATOR",
		})
		req := httptest.NewRequest("POST", "/api/employees/", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("Expected 201, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/employees/:nik", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{
			"name": "Updated Test Employee",
			"dept": "OPERATION", "pos": "OPERATOR",
		})
		req := httptest.NewRequest("PUT", "/api/employees/503264999", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE /api/employees/:nik", func(t *testing.T) {
		req := httptest.NewRequest("DELETE", "/api/employees/503264999", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/employees/:nik/competencies", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/employees/503264133/competencies", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/employees/:nik/competencies", func(t *testing.T) {
		body, _ := json.Marshal([]interface{}{
			map[string]interface{}{
				"type":     "simper",
				"category": "A",
				"expiry":   "2026-12-31",
			},
		})
		req := httptest.NewRequest("PUT", "/api/employees/503264133/competencies", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/employees/:nik/photo - missing file returns 400", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/api/employees/503264133/photo", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("Expected 400 (missing file), got %d", resp.StatusCode)
		}
	})
}

// helper: kirim request JSON ber-token, kembalikan status + body terparse.
func doJSON(t *testing.T, app *fiber.App, method, path, token string, payload interface{}) (int, map[string]interface{}) {
	t.Helper()
	var reader *bytes.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	var body map[string]interface{}
	_ = json.Unmarshal(raw, &body)
	return resp.StatusCode, body
}

// Riwayat Medis (medis + medMonitor) di balik modul RBAC `medical`
// (migrasi 000030): tanpa modul itu GET memulangkan kosong dan PUT
// MEMPERTAHANKAN nilai tersimpan, bukan menimpanya.
func TestEmployeeMedicalRBAC(t *testing.T) {
	app, super := setupTestApp()

	base := map[string]string{
		"name": "Angel Test", "dept": "OPERATION", "pos": "OPERATOR",
		"status": "aktif",
	}

	t.Run("superadmin menulis & membaca riwayat medis", func(t *testing.T) {
		body := map[string]string{}
		for k, v := range base {
			body[k] = v
		}
		body["medis"] = "Riwayat asma ringan"
		body["medMonitor"] = "High" // dinormalkan ke lowercase
		if st, _ := doJSON(t, app, "PUT", "/api/employees/503264133", super, body); st != http.StatusOK {
			t.Fatalf("PUT medis: expected 200, got %d", st)
		}
		st, resp := doJSON(t, app, "GET", "/api/employees/503264133", super, nil)
		if st != http.StatusOK {
			t.Fatalf("GET: expected 200, got %d", st)
		}
		data := resp["data"].(map[string]interface{})
		if data["medis"] != "Riwayat asma ringan" || data["medMonitor"] != "high" {
			t.Fatalf("medis=%v medMonitor=%v, ingin terisi (monitor lowercase)", data["medis"], data["medMonitor"])
		}
	})

	t.Run("medMonitor liar ditolak 422", func(t *testing.T) {
		body := map[string]string{}
		for k, v := range base {
			body[k] = v
		}
		body["medMonitor"] = "banana"
		if st, _ := doJSON(t, app, "PUT", "/api/employees/503264133", super, body); st != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d", st)
		}
	})

	// Role employees:manage TANPA medical + user pemakainya — dibuat lewat
	// API supaya hashing password dan seluruh jalurnya sama dengan produksi.
	st, roleResp := doJSON(t, app, "POST", "/api/roles/", super, map[string]interface{}{
		"name":  "Admin Tanpa Medis",
		"perms": map[string]string{"employees": "manage"},
	})
	if st != http.StatusCreated {
		t.Fatalf("create role: expected 201, got %d", st)
	}
	roleID := fmt.Sprintf("%.0f", roleResp["data"].(map[string]interface{})["id"].(float64))
	if st, _ := doJSON(t, app, "POST", "/api/users/", super, map[string]interface{}{
		"email": "nomed@unggul.co.id", "name": "No Med", "password": "nomed12345",
		"nik": "503264995", "roles": []string{roleID},
	}); st != http.StatusCreated {
		t.Fatalf("create user: expected 201, got %d", st)
	}
	st, loginResp := doJSON(t, app, "POST", "/api/auth/login", "", map[string]string{
		"nik": "503264995", "password": "nomed12345",
	})
	if st != http.StatusOK {
		t.Fatalf("login user tanpa medical: expected 200, got %d", st)
	}
	nomed := loginResp["data"].(map[string]interface{})["token"].(string)

	t.Run("tanpa medical: GET detail & list memulangkan kosong", func(t *testing.T) {
		_, resp := doJSON(t, app, "GET", "/api/employees/503264133", nomed, nil)
		data := resp["data"].(map[string]interface{})
		if data["medis"] != "" || data["medMonitor"] != "" {
			t.Fatalf("medis=%v medMonitor=%v, harus kosong", data["medis"], data["medMonitor"])
		}
		_, list := doJSON(t, app, "GET", "/api/employees/", nomed, nil)
		items := list["data"].(map[string]interface{})["items"].([]interface{})
		for _, it := range items {
			row := it.(map[string]interface{})
			if row["medis"] != "" || row["medMonitor"] != "" {
				t.Fatalf("list bocor: nik=%v medis=%v", row["nik"], row["medis"])
			}
		}
	})

	t.Run("tanpa medical: PUT tidak menimpa riwayat medis", func(t *testing.T) {
		body := map[string]string{}
		for k, v := range base {
			body[k] = v
		}
		body["medis"] = "COBA HAPUS"
		body["medMonitor"] = "low"
		if st, _ := doJSON(t, app, "PUT", "/api/employees/503264133", nomed, body); st != http.StatusOK {
			t.Fatalf("PUT: expected 200, got %d", st)
		}
		_, resp := doJSON(t, app, "GET", "/api/employees/503264133", super, nil)
		data := resp["data"].(map[string]interface{})
		if data["medis"] != "Riwayat asma ringan" || data["medMonitor"] != "high" {
			t.Fatalf("riwayat medis berubah oleh akun tanpa medical: medis=%v medMonitor=%v", data["medis"], data["medMonitor"])
		}
	})
}

// Kompetensi revisi 1 Sep 2026: eq (kode Eq. Class) tersimpan berdampingan
// dengan cls (Type EGI) dan ikut pulang di GET.
func TestEmployeeCompetencyEqClass(t *testing.T) {
	app, token := setupTestApp()

	body := []map[string]string{
		{"cls": "HD 785 / 777", "eq": "HD", "exp": "2027-06-30"},
		{"cls": "GRADER", "eq": "GD", "simper": "Kelas A", "exp": "2027-01-31"},
	}
	if st, _ := doJSON(t, app, "PUT", "/api/employees/503264133/competencies", token, body); st != http.StatusOK {
		t.Fatalf("PUT competencies: expected 200, got %d", st)
	}
	st, resp := doJSON(t, app, "GET", "/api/employees/503264133/competencies", token, nil)
	if st != http.StatusOK {
		t.Fatalf("GET competencies: expected 200, got %d", st)
	}
	rows := resp["data"].([]interface{})
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}
	got := map[string]string{}
	for _, r := range rows {
		row := r.(map[string]interface{})
		got[row["cls"].(string)] = row["eq"].(string)
	}
	if got["HD 785 / 777"] != "HD" || got["GRADER"] != "GD" {
		t.Fatalf("eq tidak ikut tersimpan: %v", got)
	}
}
