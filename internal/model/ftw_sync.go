package model

import "time"

// FTWSourceRow adalah satu baris hasil query ke database wearable
// (public.summaries). Bentuknya sengaja rata dan sudah dinormalkan di SQL
// (shift diturunkan, send_time/send_date di-cast ke teks) supaya lapisan Go
// tidak perlu menebak tipe driver untuk `time(0)` dan `date`.
type FTWSourceRow struct {
	SummaryID    int64  `gorm:"column:summary_id"`
	NIK          string `gorm:"column:nik"`
	LogDate      string `gorm:"column:log_date"`
	Shift        string `gorm:"column:shift"`
	SleepMinutes *int   `gorm:"column:sleep_minutes"`
	SendTime     string `gorm:"column:send_time"`
	// Naif (tanpa zona), jam dinding server sumber = WITA.
	SubmittedAt time.Time `gorm:"column:submitted_at"`
	// Nilai yang dipakai sebagai watermark: perubahan terakhir baris ini.
	ChangedAt time.Time `gorm:"column:changed_at"`
}

// FTWSyncState menyimpan watermark terakhir yang sudah berhasil dipersist.
// Berbeda dengan FingerprintWorker yang menyimpan watermark di memori (aman
// karena mesin fingerprint selalu mengembalikan log penuh), di sini watermark
// harus bertahan lintas restart: kalau hilang, worker akan menarik ulang dari
// awal lookback pada setiap kali server naik.
type FTWSyncState struct {
	Source        string     `gorm:"column:source;primaryKey"`
	LastWatermark *time.Time `gorm:"column:last_watermark"`
	UpdatedAt     time.Time  `gorm:"column:updated_at"`
}

func (FTWSyncState) TableName() string { return "ftw_sync_state" }

// FTWSyncRun adalah jejak audit satu tarikan.
type FTWSyncRun struct {
	ID            uint       `gorm:"column:id;primaryKey;autoIncrement"`
	Source        string     `gorm:"column:source"`
	StartedAt     time.Time  `gorm:"column:started_at"`
	FinishedAt    *time.Time `gorm:"column:finished_at"`
	WatermarkFrom *time.Time `gorm:"column:watermark_from"`
	WatermarkTo   *time.Time `gorm:"column:watermark_to"`
	RowsFetched   int        `gorm:"column:rows_fetched"`
	RowsUpserted  int        `gorm:"column:rows_upserted"`
	RowsSkipped   int        `gorm:"column:rows_skipped"`
	Status        string     `gorm:"column:status"`
	Error         string     `gorm:"column:error"`
}

func (FTWSyncRun) TableName() string { return "ftw_sync_runs" }
