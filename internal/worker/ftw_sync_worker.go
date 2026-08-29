package worker

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"universev/internal/config"
	"universev/internal/model"
	"universev/internal/repository"
	"universev/internal/service"
)

// ftwSyncSourceName menandai baris ftw_sync_state/ftw_sync_runs. Konstanta
// supaya kalau kelak ada sumber kedua, keduanya punya watermark terpisah.
const ftwSyncSourceName = "wearable_summaries"

// FTWSyncWorker menarik kiriman Fit-To-Work dari database wearable secara
// berkala dan meng-upsert-nya ke ftw_logs.
//
// Perbedaan penting dengan FingerprintWorker: watermark di sini DIPERSIST ke
// tabel (ftw_sync_state), bukan disimpan di memori. Mesin fingerprint selalu
// mengembalikan log penuh sehingga watermark yang hilang saat restart hanya
// berarti pengulangan kerja; di sini query ke sumber dibatasi oleh watermark,
// jadi kehilangannya berarti menarik ulang seluruh rentang lookback tiap kali
// server naik.
type FTWSyncWorker struct {
	cfg        *config.Config
	sourceRepo *repository.FTWSourceRepo
	ftwRepo    *repository.FTWRepo
	stateRepo  *repository.FTWSyncStateRepo
	settings   *repository.SettingsRepo

	ticker   *time.Ticker
	stopChan chan struct{}
	// TryLock, bukan Lock: kalau satu tarikan melar melewati interval tick,
	// tick berikutnya dilewati begitu saja. Mengantre hanya akan menumpuk
	// pekerjaan yang datanya toh sudah usang.
	syncMu sync.Mutex
}

func NewFTWSyncWorker(
	cfg *config.Config,
	sourceRepo *repository.FTWSourceRepo,
	ftwRepo *repository.FTWRepo,
	stateRepo *repository.FTWSyncStateRepo,
	settings *repository.SettingsRepo,
) *FTWSyncWorker {
	return &FTWSyncWorker{
		cfg:        cfg,
		sourceRepo: sourceRepo,
		ftwRepo:    ftwRepo,
		stateRepo:  stateRepo,
		settings:   settings,
		stopChan:   make(chan struct{}),
	}
}

func (w *FTWSyncWorker) Start() {
	interval := w.cfg.FTWSyncInterval
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	w.ticker = time.NewTicker(interval)

	go func() {
		log.Printf("[FTWSync] Worker aktif. Tick tiap %v, window %s (%s).",
			interval, formatWindows(w.cfg.FTWSyncWindows), w.cfg.FTWSyncLocation)

		// Tarikan pertama langsung, supaya restart di tengah window tidak
		// menunggu satu interval penuh.
		w.tick()

		for {
			select {
			case <-w.ticker.C:
				w.tick()
			case <-w.stopChan:
				w.ticker.Stop()
				log.Println("[FTWSync] Worker berhenti.")
				return
			}
		}
	}()
}

func (w *FTWSyncWorker) Stop() {
	close(w.stopChan)
}

// tick adalah gerbang window: di luar jam yang dikonfigurasi, tidak ada query
// sama sekali ke database sumber. Ticker sengaja tetap berdetak sepanjang hari
// alih-alih memakai empat entri cron terpisah — satu jadwal, dan restart di
// jam berapa pun langsung kembali ke perilaku yang benar.
func (w *FTWSyncWorker) tick() {
	now := time.Now().In(w.cfg.FTWSyncLocation)
	if !config.InAnyWindow(w.cfg.FTWSyncWindows, now) {
		return
	}
	if !w.syncMu.TryLock() {
		log.Println("[FTWSync] Tarikan sebelumnya masih jalan; tick ini dilewati.")
		return
	}
	defer w.syncMu.Unlock()

	if _, err := w.syncOnce(now); err != nil {
		log.Printf("[FTWSync] Tarikan gagal: %v", err)
	}
}

// SyncNow menjalankan satu tarikan di luar jadwal, mengabaikan window.
// Disediakan untuk penarikan manual/backfill; belum dipasang ke rute HTTP.
func (w *FTWSyncWorker) SyncNow() (int, error) {
	w.syncMu.Lock()
	defer w.syncMu.Unlock()
	return w.syncOnce(time.Now().In(w.cfg.FTWSyncLocation))
}

func (w *FTWSyncWorker) syncOnce(now time.Time) (int, error) {
	lookback := w.cfg.FTWSyncLookbackDays
	if lookback < 0 {
		lookback = 0
	}

	// Watermark disimpan sebagai jam dinding SUMBER (WITA). Belum ada
	// watermark = tarik seluruh rentang lookback.
	since := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, -lookback)
	if wm, err := w.stateRepo.GetWatermark(ftwSyncSourceName); err != nil {
		log.Printf("[FTWSync] Gagal membaca watermark (%v); memakai rentang lookback penuh.", err)
	} else if wm != nil {
		since = wm.Add(-w.cfg.FTWSyncOverlap)
	}

	// Rentang tanggal menjaga index parsial di sumber tetap terpakai. Batas
	// bawahnya ikut mundur bila watermark sudah tertinggal jauh (mis. worker
	// mati beberapa hari), supaya tidak ada hari yang terlewat diam-diam.
	dateFrom := now.AddDate(0, 0, -lookback)
	if since.Before(dateFrom) {
		dateFrom = since
	}

	run, err := w.stateRepo.StartRun(ftwSyncSourceName, since)
	if err != nil {
		log.Printf("[FTWSync] Gagal mencatat mulai tarikan: %v", err)
		run = &model.FTWSyncRun{}
	}

	upserted, syncErr := w.pullAndPersist(now, dateFrom, since, run)

	status, errMsg := "success", ""
	if syncErr != nil {
		status, errMsg = "failed", syncErr.Error()
	}
	if err := w.stateRepo.FinishRun(run, status, errMsg); err != nil {
		log.Printf("[FTWSync] Gagal menutup jejak audit: %v", err)
	}
	return upserted, syncErr
}

func (w *FTWSyncWorker) pullAndPersist(now, dateFrom, since time.Time, run *model.FTWSyncRun) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), w.cfg.FTWSyncQueryTimeout)
	defer cancel()

	rows, err := w.sourceRepo.FetchChanged(
		ctx,
		dateFrom.Format("2006-01-02"),
		now.Format("2006-01-02"),
		since,
	)
	if err != nil {
		return 0, fmt.Errorf("query sumber: %w", err)
	}
	run.RowsFetched = len(rows)
	if len(rows) == 0 {
		// Watermark sengaja TIDAK dimajukan saat kosong: memajukannya ke
		// waktu sekarang bisa melewati baris yang updated_at-nya lebih tua
		// tapi commit-nya menyusul.
		return 0, nil
	}

	known, err := w.knownNIKs()
	if err != nil {
		return 0, fmt.Errorf("baca daftar NIK: %w", err)
	}

	rules := service.GetFtwRules(w.settings)

	recs := make([]model.FTWRecord, 0, len(rows))
	var maxChanged time.Time
	skipped := 0

	for _, row := range rows {
		// employee_nik ber-FK ke employees(nik). NIK yang belum terdaftar di
		// sini akan menggagalkan SELURUH batch kalau dibiarkan lolos, jadi
		// disaring dan dihitung — bukan didiamkan.
		if !known[row.NIK] {
			skipped++
			continue
		}
		if row.Shift != "pagi" && row.Shift != "malam" {
			skipped++
			continue
		}

		// Status/rest_hours/can_work SELALU dihitung ulang di sini memakai
		// business_rules, bukan diambil dari is_fit1/2/3 di sumber: ambang
		// tidurnya bisa diubah admin dan harus konsisten dengan hasil
		// POST /api/ftw/evaluate.
		eval := service.FtwEvaluateWithRules(row.SleepMinutes, rules)

		summaryID := row.SummaryID
		recs = append(recs, model.FTWRecord{
			NIK:      row.NIK,
			Shift:    row.Shift,
			SleepMin: row.SleepMinutes,
			// sleep_text dari sumber tidak dipakai: formatnya tidak dijamin
			// sama dengan yang diharapkan FE ("7 j 20 m").
			Sleep:           service.FmtSleepMin(row.SleepMinutes, false),
			St:              model.FTWStatus(eval.Status),
			RestHours:       eval.RestHours,
			CanWork:         eval.CanWork,
			SendTime:        row.SendTime,
			Date:            model.DateOnly(row.LogDate),
			SubmittedAt:     asSourceLocal(row.SubmittedAt, w.cfg.FTWSyncLocation),
			Source:          "sync",
			SourceSummaryID: &summaryID,
		})

		if row.ChangedAt.After(maxChanged) {
			maxChanged = row.ChangedAt
		}
	}
	run.RowsSkipped = skipped

	if len(recs) == 0 {
		if skipped > 0 {
			log.Printf("[FTWSync] %d baris dilewati (NIK tidak terdaftar / shift tidak valid), tidak ada yang ditulis.", skipped)
		}
		return 0, nil
	}

	upserted, err := w.ftwRepo.UpsertSynced(recs)
	if err != nil {
		return 0, fmt.Errorf("upsert ftw_logs: %w", err)
	}
	run.RowsUpserted = upserted

	// Watermark dimajukan HANYA setelah upsert sukses.
	if !maxChanged.IsZero() {
		run.WatermarkTo = &maxChanged
		if err := w.stateRepo.SetWatermark(ftwSyncSourceName, maxChanged); err != nil {
			// Bukan kegagalan tarikan: datanya sudah masuk. Tick berikutnya
			// hanya akan menarik ulang rentang yang sama, dan upsert-nya
			// idempoten.
			log.Printf("[FTWSync] Gagal menyimpan watermark: %v", err)
		}
	}

	log.Printf("[FTWSync] %d baris ditarik, %d ditulis, %d dilewati (watermark %s).",
		len(rows), upserted, skipped, maxChanged.Format("2006-01-02 15:04:05"))
	return upserted, nil
}

// knownNIKs membaca seluruh NIK karyawan sekali per tarikan. Jauh lebih murah
// daripada menabrak pelanggaran FK per baris, dan membuat jumlah baris yang
// dilewati bisa dilaporkan.
func (w *FTWSyncWorker) knownNIKs() (map[string]bool, error) {
	niks, err := w.ftwRepo.ListEmployeeNIKs()
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(niks))
	for _, n := range niks {
		set[n] = true
	}
	return set, nil
}

// asSourceLocal menafsirkan timestamp naif dari sumber sebagai jam dinding
// zona sumber. Driver mengembalikannya ber-Location UTC padahal angkanya
// adalah waktu WITA; tanpa koreksi ini submitted_at (TIMESTAMPTZ) di lokal
// akan meleset 8 jam.
func asSourceLocal(t time.Time, loc *time.Location) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)
}

func formatWindows(ws []config.TimeWindow) string {
	if len(ws) == 0 {
		return "sepanjang hari"
	}
	out := ""
	for i, w := range ws {
		if i > 0 {
			out += ","
		}
		out += w.String()
	}
	return out
}
