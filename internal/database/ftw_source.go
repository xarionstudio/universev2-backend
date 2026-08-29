package database

import (
	"fmt"
	"log"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"universev/internal/config"
)

// NewFTWSourceDB membuka koneksi READ-ONLY ke database wearable. Pool-nya
// sengaja kecil: worker hanya menjalankan satu query tiap 10 menit, dan
// koneksi menganggur ke server lain di jaringan lebih mudah putus daripada
// koneksi lokal — biarkan cepat didaur ulang.
//
// Kredensial yang dipakai sebaiknya user Postgres read-only di sisi sumber;
// kode ini tidak pernah menulis apa pun ke sana.
func NewFTWSourceDB(cfg *config.Config) (*gorm.DB, error) {
	if cfg.FTWSyncDBHost == "" || cfg.FTWSyncDBName == "" {
		return nil, fmt.Errorf("FTW_SYNC_DB_HOST dan FTW_SYNC_DB_NAME wajib diisi saat FTW_SYNC_ENABLED=true")
	}

	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		cfg.FTWSyncDBHost, cfg.FTWSyncDBPort, cfg.FTWSyncDBUser,
		cfg.FTWSyncDBPassword, cfg.FTWSyncDBName, cfg.FTWSyncDBSSLMode,
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("gagal konek ke database sumber FTW: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil sql.DB sumber FTW: %w", err)
	}
	sqlDB.SetMaxOpenConns(4)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(10 * time.Minute)
	sqlDB.SetConnMaxIdleTime(2 * time.Minute)

	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("gagal ping database sumber FTW: %w", err)
	}

	log.Printf("[Database] Koneksi sumber FTW terhubung (%s/%s).", cfg.FTWSyncDBHost, cfg.FTWSyncDBName)
	return db, nil
}
