package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"universev/pkg/solutionx100c"
)

// startMockServer runs the mock handler on an ephemeral port and returns a
// real solutionx100c.Client pointing at it — the exact client the backend
// worker uses, so this test proves end-to-end compatibility with the parser.
func startMockServer(t *testing.T, device *mockDevice) *solutionx100c.Client {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/iWsService", device.handleIWsService)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	host, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host:port: %v", err)
	}
	port, _ := strconv.Atoi(portStr)

	return solutionx100c.NewClient(host, port, 0)
}

func TestFetchAttLogReturnsSeededScans(t *testing.T) {
	niks := []string{"503264133", "503264134", "503264136"}
	device := newMockDevice(niks)
	client := startMockServer(t, device)

	records, err := client.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog failed: %v", err)
	}
	if len(records) != len(niks) {
		t.Fatalf("expected %d records, got %d", len(niks), len(records))
	}

	// Catatan: client mem-parse DateTime tanpa zona waktu (hasilnya UTC),
	// jadi bandingkan wall-clock string, bukan selisih time.Time langsung.
	for i, rec := range records {
		if rec.NIK != niks[i] {
			t.Errorf("record %d: expected NIK %s, got %s", i, niks[i], rec.NIK)
		}
		expected := device.logs[i].Timestamp.Format(dateTimeLayout)
		got := rec.Timestamp.Format(dateTimeLayout)
		if got != expected {
			t.Errorf("record %d: expected timestamp %s, got %s", i, expected, got)
		}
	}
}

func TestClearAttLogFlushesMemory(t *testing.T) {
	device := newMockDevice([]string{"503264133", "503264134"})
	client := startMockServer(t, device)

	before, err := client.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog (before clear) failed: %v", err)
	}
	if len(before) == 0 {
		t.Fatal("expected records before clear, got none")
	}

	if err := client.ClearAttLog(); err != nil {
		t.Fatalf("ClearAttLog failed: %v", err)
	}

	after, err := client.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog (after clear) failed: %v", err)
	}
	if len(after) != 0 {
		t.Fatalf("expected 0 records after clear, got %d", len(after))
	}
}

func TestSimulatedScanRefillsAfterClear(t *testing.T) {
	device := newMockDevice([]string{"503264136"})
	client := startMockServer(t, device)

	if err := client.ClearAttLog(); err != nil {
		t.Fatalf("ClearAttLog failed: %v", err)
	}

	// Simulasikan karyawan scan lagi setelah log dikosongkan.
	device.addSimulatedScan()

	records, err := client.FetchAttLog()
	if err != nil {
		t.Fatalf("FetchAttLog failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 record after simulated scan, got %d", len(records))
	}
	if records[0].NIK != "503264136" {
		t.Errorf("expected NIK 503264136, got %s", records[0].NIK)
	}
}
