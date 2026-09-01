package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMasterDataEndpoints(t *testing.T) {
	app, token := setupTestApp()

	t.Run("GET /api/master/egi", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/master/egi", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/master/product", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/master/product", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/master/product dikunci huruf kapital", func(t *testing.T) {
		// Aturan penulisan 29 Agu 2026: nama & kode Product / Merek kapital.
		body, _ := json.Marshal(map[string]string{"code": "hino-dutro", "name": "  hino dutro  "})
		req := httptest.NewRequest("POST", "/api/master/product", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("Expected 201, got %d", resp.StatusCode)
		}
		var env struct {
			Data struct {
				Code string `json:"code"`
				Name string `json:"name"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env.Data.Name != "HINO DUTRO" {
			t.Errorf("name should be uppercased, got %q", env.Data.Name)
		}
		if env.Data.Code != "HINO-DUTRO" {
			t.Errorf("code should be uppercased, got %q", env.Data.Code)
		}
	})

	t.Run("POST /api/master/egi", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"code": "NEW-EGI", "name": "New EGI Type"})
		req := httptest.NewRequest("POST", "/api/master/egi", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("Expected 201, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/master/egi/:code", func(t *testing.T) {
		// :id di path sebenarnya CODE — NEW-EGI dibuat subtest POST di atas
		body, _ := json.Marshal(map[string]string{"name": "Updated EGI"})
		req := httptest.NewRequest("PUT", "/api/master/egi/NEW-EGI", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT kode tak dikenal = 404", func(t *testing.T) {
		// dulu no-op senyap ber-200 (edit hantu)
		body, _ := json.Marshal(map[string]string{"name": "Ghost"})
		req := httptest.NewRequest("PUT", "/api/master/egi/TIDAK-ADA", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("Expected 404, got %d", resp.StatusCode)
		}
	})

	t.Run("POST kode duplikat = 409", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"code": "NEW-EGI", "name": "Duplicate"})
		req := httptest.NewRequest("POST", "/api/master/egi", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusConflict {
			t.Errorf("Expected 409, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE /api/master/egi/:code", func(t *testing.T) {
		req := httptest.NewRequest("DELETE", "/api/master/egi/NEW-EGI", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE kode tak dikenal = 404", func(t *testing.T) {
		req := httptest.NewRequest("DELETE", "/api/master/egi/NEW-EGI", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("Expected 404, got %d", resp.StatusCode)
		}
	})
}

// Klasifikasi Type EGI per Eq. Class (migrasi 000031): eqClass ikut
// tersimpan saat create (dinormalkan KAPITAL), bisa diubah lewat PUT,
// dan ikut pulang di GET.
func TestMasterEgiEqClass(t *testing.T) {
	app, token := setupTestApp()

	st, created := doJSON(t, app, "POST", "/api/master/egi", token, map[string]interface{}{
		"code": "QA-HD777", "name": "QA HD 777", "eqClass": "hd",
	})
	if st != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d", st)
	}
	if created["data"].(map[string]interface{})["eqClass"] != "HD" {
		t.Fatalf("eqClass tidak dinormalkan KAPITAL: %v", created["data"])
	}

	if st, _ := doJSON(t, app, "PUT", "/api/master/egi/QA-HD777", token, map[string]interface{}{
		"eqClass": "EX",
	}); st != http.StatusOK {
		t.Fatalf("update eqClass: expected 200, got %d", st)
	}

	st, list := doJSON(t, app, "GET", "/api/master/egi?search=QA+HD+777", token, nil)
	if st != http.StatusOK {
		t.Fatalf("list: expected 200, got %d", st)
	}
	rows := list["data"].(map[string]interface{})["entries"].([]interface{})
	if len(rows) != 1 || rows[0].(map[string]interface{})["eqClass"] != "EX" {
		t.Fatalf("eqClass tidak ikut pulang/terubah: %v", rows)
	}

	if st, _ := doJSON(t, app, "DELETE", "/api/master/egi/QA-HD777", token, nil); st != http.StatusOK {
		t.Fatalf("cleanup: expected 200, got %d", st)
	}
}
