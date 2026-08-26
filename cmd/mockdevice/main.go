// Command mockdevice runs a fake Solution X100C fingerprint machine so the
// attendance sync flow (worker + "Tarik Absen" button) can be tested locally
// without physical hardware.
//
// It speaks just enough of the machine's SOAP dialect on POST /iWsService:
//   - <GetAttLog>  → returns the in-memory attendance log
//   - <ClearData>  → flushes the in-memory log (kept for protocol testing only:
//     the worker never sends ClearData anymore — machine memory is never wiped)
//
// The XML response format mirrors exactly what pkg/solutionx100c.ParseAttLogResponse
// expects: <GetAttLogResponse> containing <Row> blocks with <PIN>, <DateTime>
// ("2006-01-02 15:04:05") and <Status> tags.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// defaultNIKs diambil dari migrations/000002_seed_data.up.sql supaya hasil
// tarik absen langsung nyambung ke karyawan seed:
//   - 503264133 First Angel Paustine
//   - 503264134 Rahmat Hidayat
//   - 503264136 Siti Nurhaliza
const defaultNIKs = "503264133,503264134,503264136"

const dateTimeLayout = "2006-01-02 15:04:05"

// SOAP envelope mimicking the real X100C response framing. The backend parser
// only looks for the inner <GetAttLogResponse> block, but we keep the wrapper
// for realism.
const (
	soapHeader = `<?xml version="1.0" encoding="iso8859-1" standalone="no"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/"><SOAP-ENV:Body>`
	soapFooter = `</SOAP-ENV:Body></SOAP-ENV:Envelope>`
)

// scanEntry adalah satu scan absen yang tersimpan di memori mock.
type scanEntry struct {
	NIK       string
	Timestamp time.Time
	Status    int // 0 = check-in, 1 = check-out (backend hanya memakai NIK & timestamp)
}

// mockDevice holds the in-memory attendance log and simulates employees
// scanning periodically.
type mockDevice struct {
	mu       sync.Mutex
	niks     []string
	logs     []scanEntry
	nextIdx  int // index NIK berikutnya untuk scan simulasi (round-robin)
	scanFlip int // untuk menyelang-nyeling status check-in/check-out
}

func newMockDevice(niks []string) *mockDevice {
	d := &mockDevice{niks: niks}
	d.seedInitialScans(time.Now())
	return d
}

// seedInitialScans creates one scan per NIK a few minutes before server start,
// so the very first sync already pulls data.
func (d *mockDevice) seedInitialScans(now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, nik := range d.niks {
		ts := now.Add(-time.Duration(len(d.niks)-i) * 2 * time.Minute)
		d.logs = append(d.logs, scanEntry{NIK: nik, Timestamp: ts, Status: 0})
		log.Printf("[MockDevice] Log awal: NIK %s scan pada %s", nik, ts.Format(dateTimeLayout))
	}
}

// addSimulatedScan appends one scan for the next NIK (round-robin), as if an
// employee just pressed their finger on the machine.
func (d *mockDevice) addSimulatedScan() {
	d.mu.Lock()
	defer d.mu.Unlock()
	nik := d.niks[d.nextIdx%len(d.niks)]
	d.nextIdx++
	d.scanFlip++
	entry := scanEntry{NIK: nik, Timestamp: time.Now(), Status: d.scanFlip % 2}
	d.logs = append(d.logs, entry)
	log.Printf("[MockDevice] Scan simulasi: NIK %s pada %s (total log: %d)",
		nik, entry.Timestamp.Format(dateTimeLayout), len(d.logs))
}

// clear flushes the in-memory log, mirroring the machine's <ClearData> behaviour.
func (d *mockDevice) clear() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(d.logs)
	d.logs = nil
	return n
}

// renderAttLogResponse builds the <GetAttLogResponse> body in the exact shape
// pkg/solutionx100c.ParseAttLogResponse parses.
func (d *mockDevice) renderAttLogResponse() (string, int) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var b strings.Builder
	b.WriteString(soapHeader)
	b.WriteString("<GetAttLogResponse>")
	for _, e := range d.logs {
		fmt.Fprintf(&b, "<Row><PIN>%s</PIN><DateTime>%s</DateTime><Verified>1</Verified><Status>%d</Status><WorkCode>0</WorkCode></Row>",
			e.NIK, e.Timestamp.Format(dateTimeLayout), e.Status)
	}
	b.WriteString("</GetAttLogResponse>")
	b.WriteString(soapFooter)
	return b.String(), len(d.logs)
}

// handleIWsService serves POST /iWsService for both GetAttLog and ClearData.
func (d *mockDevice) handleIWsService(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		log.Printf("[MockDevice] %s %s dari %s ditolak (hanya POST)", r.Method, r.URL.Path, r.RemoteAddr)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}
	body := string(bodyBytes)

	w.Header().Set("Content-Type", "text/xml")

	switch {
	case strings.Contains(body, "GetAttLog"):
		resp, count := d.renderAttLogResponse()
		log.Printf("[MockDevice] GetAttLog dari %s → mengirim %d record", r.RemoteAddr, count)
		fmt.Fprint(w, resp)

	case strings.Contains(body, "ClearData"):
		cleared := d.clear()
		log.Printf("[MockDevice] ClearData dari %s → %d record dihapus dari memori", r.RemoteAddr, cleared)
		fmt.Fprint(w, soapHeader+"<ClearDataResponse><Row><Result>1</Result><Information>Successfully</Information></Row></ClearDataResponse>"+soapFooter)

	default:
		log.Printf("[MockDevice] Perintah tidak dikenal dari %s: %.120s", r.RemoteAddr, body)
		http.Error(w, "unknown command", http.StatusBadRequest)
	}
}

func main() {
	port := flag.Int("port", 8899, "port HTTP mock device")
	niksFlag := flag.String("niks", defaultNIKs, "daftar NIK karyawan (dipisah koma) yang disimulasikan scan")
	interval := flag.Duration("interval", 2*time.Minute, "jarak waktu antar scan simulasi")
	flag.Parse()

	var niks []string
	for _, n := range strings.Split(*niksFlag, ",") {
		if n = strings.TrimSpace(n); n != "" {
			niks = append(niks, n)
		}
	}
	if len(niks) == 0 {
		log.Fatal("[MockDevice] Flag -niks tidak boleh kosong")
	}

	device := newMockDevice(niks)

	// Simulasi karyawan scan tiap beberapa menit, supaya sync berikutnya
	// selalu membawa data baru. (Worker tidak lagi mengirim ClearData —
	// log menumpuk di memori mock, sama seperti mesin sungguhan.)
	go func() {
		ticker := time.NewTicker(*interval)
		defer ticker.Stop()
		for range ticker.C {
			device.addSimulatedScan()
		}
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/iWsService", device.handleIWsService)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("[MockDevice] Mock Solution X100C listening di %s (endpoint POST /iWsService)", addr)
	log.Printf("[MockDevice] NIK simulasi: %s | scan baru tiap %s", strings.Join(niks, ", "), *interval)
	log.Printf("[MockDevice] Daftarkan device di backend: IP 127.0.0.1 (atau host.docker.internal jika backend di Docker), Port %d, ComKey 0", *port)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("[MockDevice] Gagal menjalankan server: %v", err)
	}
}
