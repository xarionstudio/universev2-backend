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
