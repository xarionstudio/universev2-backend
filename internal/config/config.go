package config

import (
	"log"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName              string
	AppEnv               string
	AppPort              string
	AppURL               string
	DBHost               string
	DBPort               string
	DBUser               string
	DBPassword           string
	DBName               string
	DBSSLMode            string
	DBMaxPoolSize        int
	DBMinPoolSize        int
	JWTSecret            string
	JWTExpiration        time.Duration
	JWTRefreshExpiration time.Duration
	FingerprintEnabled   bool
	// Interval polling worker fingerprint dalam detik
	FingerprintSyncIntervalSec int
	CORSAllowedOrigins         string
	LogLevel                   string
	UploadDir                  string

	// ── Sinkronisasi FTW dari database wearable (public.summaries) ──
	FTWSyncEnabled    bool
	FTWSyncDBHost     string
	FTWSyncDBPort     string
	FTWSyncDBUser     string
	FTWSyncDBPassword string
	FTWSyncDBName     string
	FTWSyncDBSSLMode  string
	// Interval tick worker. Window jam yang menentukan kapan tick benar-benar
	// menarik data — di luar window tick langsung berhenti tanpa query.
	FTWSyncInterval time.Duration
	FTWSyncWindows  []TimeWindow
	// Zona waktu server SUMBER. summaries.updated_at/send_time bertipe
	// timestamp/time TANPA zona, jadi seluruh perbandingan jam (window,
	// watermark, rentang tanggal) harus memakai zona ini, bukan zona proses.
	FTWSyncLocation *time.Location
	// Batas atas satu query ke DB sumber; jaringan yang menggantung tidak
	// boleh menahan worker sampai tick berikutnya.
	FTWSyncQueryTimeout time.Duration
	// Berapa hari ke belakang ikut disapu tiap tarikan. 1 = kemarin + hari
	// ini, supaya kiriman shift malam yang melewati tengah malam tertangkap.
	FTWSyncLookbackDays int
	// Watermark dimundurkan sebesar ini sebelum dipakai, untuk menoleransi
	// selisih jam antar-server dan baris yang commit-nya terlambat. Gratis
	// karena upsert-nya idempoten.
	FTWSyncOverlap time.Duration
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	cfg := &Config{
		AppName:                    getEnv("APP_NAME", "universev"),
		AppEnv:                     getEnv("APP_ENV", "development"),
		AppPort:                    getEnv("APP_PORT", "8080"),
		AppURL:                     getEnv("APP_URL", "http://localhost:8080"),
		DBHost:                     getEnv("DB_HOST", "localhost"),
		DBPort:                     getEnv("DB_PORT", "5432"),
		DBUser:                     getEnv("DB_USER", "postgres"),
		DBPassword:                 getEnv("DB_PASSWORD", "postgres"),
		DBName:                     getEnv("DB_NAME", "universev2"),
		DBSSLMode:                  getEnv("DB_SSLMODE", "disable"),
		DBMaxPoolSize:              getEnvInt("DB_MAX_POOL_SIZE", 25),
		DBMinPoolSize:              getEnvInt("DB_MIN_POOL_SIZE", 5),
		JWTSecret:                  getEnv("JWT_SECRET", "xxcXfZH1kaSiAwiO7wluFSjfYp8fj5+AbMvdssfEfT0xRtFXrpsA7H/I5BGnpMf1"),
		FingerprintEnabled:         getEnvBool("FINGERPRINT_ENABLED", false),
		FingerprintSyncIntervalSec: getEnvInt("FINGERPRINT_SYNC_INTERVAL", 60),
		CORSAllowedOrigins:         getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000"),
		LogLevel:                   getEnv("LOG_LEVEL", "debug"),
		UploadDir:                  getEnv("UPLOAD_DIR", "uploads"),

		FTWSyncEnabled:      getEnvBool("FTW_SYNC_ENABLED", false),
		FTWSyncDBHost:       getEnv("FTW_SYNC_DB_HOST", ""),
		FTWSyncDBPort:       getEnv("FTW_SYNC_DB_PORT", "5432"),
		FTWSyncDBUser:       getEnv("FTW_SYNC_DB_USER", ""),
		FTWSyncDBPassword:   getEnv("FTW_SYNC_DB_PASSWORD", ""),
		FTWSyncDBName:       getEnv("FTW_SYNC_DB_NAME", ""),
		FTWSyncDBSSLMode:    getEnv("FTW_SYNC_DB_SSLMODE", "disable"),
		FTWSyncInterval:     getEnvDuration("FTW_SYNC_INTERVAL", 10*time.Minute),
		FTWSyncQueryTimeout: getEnvDuration("FTW_SYNC_QUERY_TIMEOUT", 60*time.Second),
		FTWSyncLookbackDays: getEnvInt("FTW_SYNC_LOOKBACK_DAYS", 1),
		FTWSyncOverlap:      getEnvDuration("FTW_SYNC_OVERLAP", 5*time.Minute),
	}

	// Window dan zona waktu sengaja gagal-diam ke default yang aman: config
	// yang salah ketik tidak boleh membuat server menolak start, tapi juga
	// tidak boleh diam-diam menarik data 24 jam sehari.
	windows, err := ParseTimeWindows(getEnv("FTW_SYNC_WINDOWS", "03:00-07:00,15:00-19:00"))
	if err != nil {
		log.Printf("[Config] FTW_SYNC_WINDOWS tidak valid (%v); memakai default 03:00-07:00,15:00-19:00", err)
		windows, _ = ParseTimeWindows("03:00-07:00,15:00-19:00")
	}
	cfg.FTWSyncWindows = windows

	tzName := getEnv("FTW_SYNC_TIMEZONE", "Asia/Makassar")
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		// Container minimal sering tanpa tzdata; jatuh ke offset tetap WITA
		// daripada diam-diam memakai UTC dan menggeser window 8 jam.
		log.Printf("[Config] Zona %q tidak dikenal (%v); memakai offset tetap UTC+8 (WITA)", tzName, err)
		loc = time.FixedZone("WITA", 8*60*60)
	}
	cfg.FTWSyncLocation = loc

	jwtExp, err := time.ParseDuration(getEnv("JWT_EXPIRATION", "24h"))
	if err != nil {
		jwtExp = 24 * time.Hour
	}
	cfg.JWTExpiration = jwtExp

	jwtRefreshExp, err := time.ParseDuration(getEnv("JWT_REFRESH_EXPIRATION", "168h"))
	if err != nil {
		jwtRefreshExp = 168 * time.Hour
	}
	cfg.JWTRefreshExpiration = jwtRefreshExp

	return cfg, nil
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if d, err := time.ParseDuration(val); err == nil && d > 0 {
			return d
		}
		log.Printf("[Config] %s=%q bukan durasi valid (mis. \"10m\"); memakai %v", key, val, defaultVal)
	}
	return defaultVal
}

func getEnvBool(key string, defaultVal bool) bool {
	if val := os.Getenv(key); val != "" {
		if b, err := strconv.ParseBool(val); err == nil {
			return b
		}
	}
	return defaultVal
}
