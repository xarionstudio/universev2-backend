package worker

import (
	"log"
	"strings"
	"sync"
	"time"

	"universev/internal/model"
	"universev/internal/repository"
	"universev/pkg/solutionx100c"
	"universev/pkg/zkteco"
)

// scanRecord is the client-agnostic shape of one fingerprint scan; both the
// SOAP client (solutionx100c) and the binary client (zkteco) map onto it.
type scanRecord struct {
	NIK       string
	Timestamp time.Time
}

type FingerprintWorker struct {
	fpRepo   *repository.FingerprintRepo
	attRepo  *repository.AttendanceRepo
	ticker   *time.Ticker
	stopChan chan struct{}
	syncMu   sync.Mutex

	// watermarks holds, per device id, the newest scan timestamp whose batch
	// was fully persisted. Device memory is NEVER cleared anymore, so every
	// fetch returns the full log again — records at or below the watermark
	// are skipped without touching the DB. In-memory only: after a backend
	// restart the map is empty and everything is re-processed, which is safe
	// because ingestion (RecordScanWithTimestamp) is idempotent.
	wmMu       sync.Mutex
	watermarks map[uint]time.Time
}

func NewFingerprintWorker(fpRepo *repository.FingerprintRepo, attRepo *repository.AttendanceRepo) *FingerprintWorker {
	return &FingerprintWorker{
		fpRepo:     fpRepo,
		attRepo:    attRepo,
		stopChan:   make(chan struct{}),
		watermarks: make(map[uint]time.Time),
	}
}

func (w *FingerprintWorker) Start(interval time.Duration) {
	if interval <= 0 {
		interval = 60 * time.Second
	}
	w.ticker = time.NewTicker(interval)

	go func() {
		log.Printf("[FingerprintWorker] Worker started. Polling every %v...", interval)
		// Run immediate initial sync
		w.SyncAllDevices()

		for {
			select {
			case <-w.ticker.C:
				w.SyncAllDevices()
			case <-w.stopChan:
				w.ticker.Stop()
				log.Println("[FingerprintWorker] Worker stopped.")
				return
			}
		}
	}()
}

func (w *FingerprintWorker) Stop() {
	close(w.stopChan)
}

// SyncAllDevicesFull clears every watermark first so the machines' FULL
// memory is replayed — the path behind the manual "Tarik Absen Sekarang"
// button, and the way to backfill scans of employees who were registered
// AFTER those scans happened (their records are skipped by the watermark on
// regular ticks). Safe because ingestion is idempotent.
func (w *FingerprintWorker) SyncAllDevicesFull() int {
	w.wmMu.Lock()
	w.watermarks = make(map[uint]time.Time)
	w.wmMu.Unlock()
	return w.SyncAllDevices()
}

func (w *FingerprintWorker) SyncAllDevices() int {
	// Serialize the periodic tick and manual SyncNow so two overlapping syncs
	// never race on the same batch/watermark.
	w.syncMu.Lock()
	defer w.syncMu.Unlock()

	devices, err := w.fpRepo.GetActiveDevices()
	if err != nil {
		log.Printf("[FingerprintWorker] Error fetching active devices from DB: %v", err)
		return 0
	}

	totalSynced := 0
	for _, dev := range devices {
		syncedCount, online := w.SyncDevice(&dev)
		_ = w.fpRepo.UpdateSyncStatus(dev.ID, online)
		totalSynced += syncedCount
	}

	if totalSynced > 0 {
		log.Printf("[FingerprintWorker] Successfully synced %d attendance logs across devices.", totalSynced)
	}

	return totalSynced
}

// fetchRecords picks the transport per device. Heuristic: port 4370 is the
// standard ZKTeco binary-protocol port, so those devices are pulled with the
// read-only binary client (pkg/zkteco); every other port (typically 80) keeps
// using the Solution X100C SOAP client (pkg/solutionx100c). Both paths are
// strictly read-only: NOTHING here ever clears or writes to the machine.
func fetchRecords(dev *model.FingerprintDevice) ([]scanRecord, error) {
	if dev.Port == 4370 {
		client := zkteco.NewClient(dev.IPAddress, dev.Port, dev.ComKey)
		recs, err := client.FetchAttLog()
		if err != nil {
			return nil, err
		}
		out := make([]scanRecord, 0, len(recs))
		for _, r := range recs {
			out = append(out, scanRecord{NIK: r.NIK, Timestamp: r.Timestamp})
		}
		return out, nil
	}

	client := solutionx100c.NewClient(dev.IPAddress, dev.Port, dev.ComKey)
	recs, err := client.FetchAttLog()
	if err != nil {
		return nil, err
	}
	out := make([]scanRecord, 0, len(recs))
	for _, r := range recs {
		out = append(out, scanRecord{NIK: r.NIK, Timestamp: r.Timestamp})
	}
	return out, nil
}

func (w *FingerprintWorker) getWatermark(deviceID uint) time.Time {
	w.wmMu.Lock()
	defer w.wmMu.Unlock()
	return w.watermarks[deviceID]
}

func (w *FingerprintWorker) setWatermark(deviceID uint, ts time.Time) {
	w.wmMu.Lock()
	defer w.wmMu.Unlock()
	w.watermarks[deviceID] = ts
}

func (w *FingerprintWorker) SyncDevice(dev *model.FingerprintDevice) (int, bool) {
	records, err := fetchRecords(dev)
	if err != nil {
		// Connection/fetch failure, device marked offline
		log.Printf("[FingerprintWorker] Device %s (%s:%d): fetch failed: %v", dev.Code, dev.IPAddress, dev.Port, err)
		return 0, false
	}

	machineLabel := dev.Name + " (" + dev.Code + ")"
	if dev.Location != "" {
		machineLabel = dev.Name + " · " + dev.Location
	}

	// Device memory is never cleared, so each fetch replays the whole log.
	// The watermark skips everything already persisted in a previous fully
	// successful batch; anything newer (or retried after a failure) goes
	// through RecordScanWithTimestamp, which is idempotent.
	watermark := w.getWatermark(dev.ID)

	synced := 0
	skipped := 0
	unknownNIK := 0
	failed := 0
	maxTS := watermark
	for _, rec := range records {
		if rec.Timestamp.After(maxTS) {
			maxTS = rec.Timestamp
		}
		if !rec.Timestamp.After(watermark) {
			skipped++
			continue
		}

		if _, err := w.attRepo.RecordScanWithTimestamp(rec.NIK, machineLabel, rec.Timestamp); err != nil {
			// NIK yang belum terdaftar sebagai karyawan bersifat permanen
			// (bukan gangguan sesaat): jangan membanjiri log per record dan
			// jangan menahan watermark — backfill-nya lewat SyncAllDevicesFull
			// atau restart backend setelah karyawannya didaftarkan.
			if isUnknownNIKErr(err) {
				unknownNIK++
				continue
			}
			failed++
			log.Printf("[FingerprintWorker] Device %s: failed to insert record NIK=%s ts=%s: %v",
				dev.Code, rec.NIK, rec.Timestamp.Format("2006-01-02 15:04:05"), err)
			continue
		}
		synced++
	}

	// Sanity clamp: satu record korup berjam masa depan tidak boleh melempar
	// watermark bertahun-tahun ke depan (semua scan asli akan ikut ter-skip).
	if now := time.Now().Add(time.Hour); maxTS.After(now) {
		maxTS = now
	}

	// Advance the watermark ONLY when no TRANSIENT failure occurred: after a
	// transient error it stays put so those records are retried next sync
	// (replays are absorbed by the idempotent ingestion). Unknown-NIK records
	// do not pin it — they cannot succeed until the employee is registered.
	if failed == 0 && maxTS.After(watermark) {
		w.setWatermark(dev.ID, maxTS)
	}

	if len(records) > 0 {
		log.Printf("[FingerprintWorker] Device %s: sync done — fetched=%d processed=%d skipped-watermark=%d unknown-nik=%d failed=%d",
			dev.Code, len(records), synced, skipped, unknownNIK, failed)
	}

	return synced, true
}

// isUnknownNIKErr reports whether an insert failed because the scanned NIK
// has no matching employee row (FK violation) — permanent until the employee
// is registered, so it must not pin the watermark the way transient DB
// errors do.
func isUnknownNIKErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "employee_nik_fkey") || strings.Contains(msg, "SQLSTATE 23503")
}
