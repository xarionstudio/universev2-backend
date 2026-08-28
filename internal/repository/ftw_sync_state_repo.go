package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"universev/internal/model"
)

// FTWSyncStateRepo menyimpan watermark dan jejak audit penarikan FTW di
// database LOKAL (bukan di sumber).
type FTWSyncStateRepo struct {
	db *gorm.DB
}

func NewFTWSyncStateRepo(db *gorm.DB) *FTWSyncStateRepo {
	return &FTWSyncStateRepo{db: db}
}

// GetWatermark mengembalikan watermark terakhir yang sudah dipersist.
// Nil berarti belum pernah ada tarikan yang berhasil — pemanggil harus jatuh
// ke rentang lookback default.
func (r *FTWSyncStateRepo) GetWatermark(source string) (*time.Time, error) {
	var st model.FTWSyncState
	err := r.db.Where("source = ?", source).First(&st).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return st.LastWatermark, nil
}

// SetWatermark memajukan watermark. Dipanggil HANYA setelah seluruh baris
// batch berhasil dipersist; kalau upsert gagal di tengah, watermark lama
// dipertahankan supaya tick berikutnya menarik ulang rentang yang sama.
func (r *FTWSyncStateRepo) SetWatermark(source string, wm time.Time) error {
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "source"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"last_watermark": wm,
			"updated_at":     time.Now(),
		}),
	}).Create(&model.FTWSyncState{
		Source:        source,
		LastWatermark: &wm,
		UpdatedAt:     time.Now(),
	}).Error
}

func (r *FTWSyncStateRepo) StartRun(source string, from time.Time) (*model.FTWSyncRun, error) {
	run := &model.FTWSyncRun{
		Source:        source,
		StartedAt:     time.Now(),
		WatermarkFrom: &from,
		Status:        "running",
	}
	if err := r.db.Create(run).Error; err != nil {
		return nil, err
	}
	return run, nil
}

// FinishRun menutup jejak audit. Errornya sengaja hanya di-log oleh pemanggil:
// gagal mencatat audit tidak boleh menggagalkan tarikan yang sudah sukses.
func (r *FTWSyncStateRepo) FinishRun(run *model.FTWSyncRun, status string, errMsg string) error {
	if run == nil || run.ID == 0 {
		return nil
	}
	now := time.Now()
	return r.db.Model(&model.FTWSyncRun{}).Where("id = ?", run.ID).Updates(map[string]interface{}{
		"finished_at":   now,
		"watermark_to":  run.WatermarkTo,
		"rows_fetched":  run.RowsFetched,
		"rows_upserted": run.RowsUpserted,
		"rows_skipped":  run.RowsSkipped,
		"status":        status,
		"error":         errMsg,
	}).Error
}
