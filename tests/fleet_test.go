package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFleetAndUnitsEndpoints(t *testing.T) {
	app, token := setupTestApp()

	t.Run("GET /api/fleet/settings", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/fleet/settings", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/fleet/settings", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{"digger": "EX5002", "loc": "Panel East"})
		req := httptest.NewRequest("POST", "/api/fleet/settings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("Expected 201, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/fleet/settings/:id", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{"digger": "EX5002", "loc": "Panel West"})
		req := httptest.NewRequest("PUT", "/api/fleet/settings/1", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE /api/fleet/settings/:id", func(t *testing.T) {
		req := httptest.NewRequest("DELETE", "/api/fleet/settings/1", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/fleet/allocations", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/fleet/allocations", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/fleet/allocations/auto", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"date": "2026-07-23", "shift": "pagi"})
		req := httptest.NewRequest("POST", "/api/fleet/allocations/auto", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/units/status", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/units/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("PUT /api/units/:code/status", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"status": "ready"})
		req := httptest.NewRequest("PUT", "/api/units/DT5108/status", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/units/:code/status-report", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"reason": "Hose hidrolik bocor"})
		req := httptest.NewRequest("POST", "/api/units/DT5108/status-report", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/units/:code/history", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/units/DT5108/history", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/units/db", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/units/db", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/units/db", func(t *testing.T) {
		// active:true — unit aktif WAJIB langsung punya baris di papan status
		// (ensureUnitStatusRow); unit nonaktif justru tidak boleh muncul.
		body, _ := json.Marshal(map[string]interface{}{
			"code": "DT9999", "egi": "HD 785", "product": "KOMATSU", "active": true,
		})
		req := httptest.NewRequest("POST", "/api/units/db", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("Expected 201, got %d", resp.StatusCode)
		}
	})

	t.Run("product unit dikunci huruf kapital", func(t *testing.T) {
		// Aturan penulisan 29 Agu 2026: "hitachi" dan "HITACHI" tidak boleh
		// hidup berdampingan — jalur tulis meng-uppercase product.
		body, _ := json.Marshal(map[string]interface{}{
			"code": "DT9998", "egi": "GRADER", "product": "  hitachi  ", "active": true,
		})
		req := httptest.NewRequest("POST", "/api/units/db", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("Expected 201, got %d", resp.StatusCode)
		}
		var env struct {
			Data struct {
				Product string `json:"product"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if env.Data.Product != "HITACHI" {
			t.Errorf("product should be uppercased, got %q", env.Data.Product)
		}
	})

	t.Run("GET /api/units/status memuat unit baru", func(t *testing.T) {
		// Regresi yang dijaga: ensureUnitStatusRow membuang error insert-nya,
		// jadi hanya pembacaan papan yang bisa membuktikan barisnya tercipta.
		req := httptest.NewRequest("GET", "/api/units/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		raw, _ := io.ReadAll(resp.Body)
		if !strings.Contains(string(raw), "DT9999") {
			t.Errorf("unit DT9999 tidak muncul di papan status setelah dibuat")
		}
	})

	t.Run("POST /api/units/db nonaktif tidak masuk papan", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{
			"code": "XX0001", "egi": "HD 785", "active": false,
		})
		req := httptest.NewRequest("POST", "/api/units/db", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("Expected 201, got %d", resp.StatusCode)
		}
		reqSt := httptest.NewRequest("GET", "/api/units/status", nil)
		reqSt.Header.Set("Authorization", "Bearer "+token)
		respSt, _ := app.Test(reqSt)
		raw, _ := io.ReadAll(respSt.Body)
		if strings.Contains(string(raw), "XX0001") {
			t.Errorf("unit nonaktif XX0001 tidak boleh muncul di papan status")
		}
	})

	t.Run("PUT /api/units/db", func(t *testing.T) {
		body, _ := json.Marshal(map[string]string{"code": "DT9999", "type": "DT777"})
		req := httptest.NewRequest("PUT", "/api/units/db", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("DELETE /api/units/db", func(t *testing.T) {
		// hapus berdasarkan KODE (parameter ?id=N lama menghapus WHERE code='N'
		// — no-op yang tetap 200), lalu buktikan barisnya benar-benar hilang
		req := httptest.NewRequest("DELETE", "/api/units/db?code=DT9999", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		reqDb := httptest.NewRequest("GET", "/api/units/db", nil)
		reqDb.Header.Set("Authorization", "Bearer "+token)
		respDb, _ := app.Test(reqDb)
		raw, _ := io.ReadAll(respDb.Body)
		if strings.Contains(string(raw), "DT9999") {
			t.Errorf("DT9999 masih ada di unit DB setelah DELETE")
		}
		// baris papan status ikut terhapus — tidak ada baris yatim
		reqSt := httptest.NewRequest("GET", "/api/units/status", nil)
		reqSt.Header.Set("Authorization", "Bearer "+token)
		respSt, _ := app.Test(reqSt)
		rawSt, _ := io.ReadAll(respSt.Body)
		if strings.Contains(string(rawSt), "DT9999") {
			t.Errorf("DT9999 masih ada di papan status setelah DELETE")
		}
	})
}
