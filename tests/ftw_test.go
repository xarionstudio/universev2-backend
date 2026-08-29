package tests

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFTWEndpoints(t *testing.T) {
	app, token := setupTestApp()

	t.Run("GET /api/ftw/today", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/ftw/today", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("GET /api/ftw/history", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/ftw/history?nik=503264133", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected 200, got %d", resp.StatusCode)
		}
	})

	t.Run("POST /api/ftw/submit", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{"nik": "503264133", "sleepMin": 440, "shift": "pagi"})
		req := httptest.NewRequest("POST", "/api/ftw/submit", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Errorf("Expected 201, got %d", resp.StatusCode)
		}
	})

	// Klasifikasi jam tidur — server yang menghitung st/restHours/canWork:
	// 300-329 istirahat+1j, 240-299 istirahat+2j, <240 pulang, >=330 fit.
	// "spare" TIDAK pernah keluar dari submit — ia turunan saat baca.
	t.Run("submit classifies per sleep band", func(t *testing.T) {
		cases := []struct {
			sleepMin  int
			wantSt    string
			wantRest  float64
			wantCanWk bool
		}{
			{345, "fit", 0, true},
			{329, "istirahat", 1, true},
			{300, "istirahat", 1, true},
			{299, "istirahat", 2, true},
			{240, "istirahat", 2, true},
			{239, "pulang", 0, false},
		}
		for _, tc := range cases {
			body, _ := json.Marshal(map[string]interface{}{
				"nik": "503264133", "sleepMin": tc.sleepMin, "shift": "pagi",
			})
			req := httptest.NewRequest("POST", "/api/ftw/submit", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			resp, _ := app.Test(req)
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("sleepMin=%d: expected 201, got %d", tc.sleepMin, resp.StatusCode)
			}
			var env struct {
				Data struct {
					St        string  `json:"st"`
					RestHours float64 `json:"restHours"`
					CanWork   bool    `json:"canWork"`
				} `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&env)
			if env.Data.St != tc.wantSt || env.Data.RestHours != tc.wantRest || env.Data.CanWork != tc.wantCanWk {
				t.Errorf("sleepMin=%d: got st=%s rest=%v canWork=%v, want st=%s rest=%v canWork=%v",
					tc.sleepMin, env.Data.St, env.Data.RestHours, env.Data.CanWork,
					tc.wantSt, tc.wantRest, tc.wantCanWk)
			}
		}
	})

	// Regresi join nama: Name/Dept bertag gorm:"-" sehingga wajib diisi lewat
	// ftwJoinResult (alias emp_name/emp_dept) — dulu selalu kosong ("—" di UI).
	t.Run("today log carries employee name & dept from join", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/ftw/today", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Expected 200, got %d", resp.StatusCode)
		}
		var env struct {
			Data struct {
				Items []struct {
					NIK  string `json:"nik"`
					Name string `json:"name"`
					Dept string `json:"dept"`
				} `json:"items"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		if len(env.Data.Items) == 0 {
			t.Fatal("expected at least one FTW log for today")
		}
		found := false
		for _, it := range env.Data.Items {
			if it.NIK == "503264133" {
				found = true
				if it.Name != "Angel Test" || it.Dept != "Operation" {
					t.Errorf("join not applied: got name=%q dept=%q", it.Name, it.Dept)
				}
			}
		}
		if !found {
			t.Error("submitted log for 503264133 not returned by /ftw/today")
		}
	})

	// Derivasi "spare": fit + punya data absen (hadir/terlambat) pada tanggal
	// log → dibaca sebagai spare. Nilai TERSIMPAN tetap "fit" (respons submit
	// membuktikannya), derivasi terjadi di jalur baca.
	t.Run("fit with attendance reads as spare", func(t *testing.T) {
		// 1. catat kehadiran hari ini
		body, _ := json.Marshal(map[string]interface{}{"nik": "503264133"})
		req := httptest.NewRequest("POST", "/api/attendance/checkin", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ := app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("checkin: expected 201, got %d", resp.StatusCode)
		}

		// 2. submit tidur cukup — respons submit tetap "fit" (band tidur murni)
		body, _ = json.Marshal(map[string]interface{}{"nik": "503264133", "sleepMin": 345, "shift": "pagi"})
		req = httptest.NewRequest("POST", "/api/ftw/submit", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ = app.Test(req)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("submit: expected 201, got %d", resp.StatusCode)
		}
		var subEnv struct {
			Data struct {
				St string `json:"st"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&subEnv)
		if subEnv.Data.St != "fit" {
			t.Errorf("submit response should stay sleep-band 'fit', got %q", subEnv.Data.St)
		}

		// 3. jalur baca menurunkannya jadi "spare"
		req = httptest.NewRequest("GET", "/api/ftw/today", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, _ = app.Test(req)
		var env struct {
			Data struct {
				Items []struct {
					NIK string `json:"nik"`
					St  string `json:"st"`
				} `json:"items"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&env)
		got := ""
		for _, it := range env.Data.Items {
			if it.NIK == "503264133" {
				got = it.St
			}
		}
		if got != "spare" {
			t.Errorf("fit + hadir should read as 'spare', got %q", got)
		}
	})

	// Regresi filter NIK: join attendance_logs membuat employee_nik ambigu
	// bila kondisi filter tidak table-qualified (dulu 500 di jalur ini —
	// dipicu halaman FTW History saat memilih operator).
	t.Run("nik filter with date range works after attendance join", func(t *testing.T) {
		for _, url := range []string{
			"/api/ftw/history?nik=503264133&date_from=2026-01-01&date_to=2026-12-31",
			"/api/ftw/today?nik=503264133",
		} {
			req := httptest.NewRequest("GET", url, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			resp, _ := app.Test(req)
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s: expected 200, got %d", url, resp.StatusCode)
			}
		}
	})
}
