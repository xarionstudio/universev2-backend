package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/logger"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/static"

	"universev/internal/config"
	"universev/internal/database"
	"universev/internal/repository"
	"universev/internal/router"
	"universev/internal/worker"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Connect to GORM PostgreSQL database
	db, err := database.NewGormDB(cfg)
	if err != nil {
		log.Printf("[Warning] Database connection failed: %v.", err)
	}

	// Run migrations automatically
	if db != nil {
		migrationsDir := os.Getenv("MIGRATIONS_DIR")
		if migrationsDir == "" {
			cwd, _ := os.Getwd()
			migrationsDir = filepath.Join(cwd, "migrations")
			if _, err := os.Stat(migrationsDir); os.IsNotExist(err) {
				migrationsDir = "../migrations"
			}
		}
		log.Printf("[Server] Running migrations from %s ...", migrationsDir)
		if err := database.RunMigrations(db, migrationsDir); err != nil {
			log.Printf("[Warning] Migration failed: %v", err)
		}

		// Identitas login = NIK: akun aktif tanpa NIK tidak bisa masuk sama
		// sekali. Sebutkan di log supaya operator tahu harus memberi NIK lewat
		// menu Users — migrasi SQL tidak punya cara memberi tahu.
		if orphans, err := repository.NewUserRepo(db).ListWithoutNIK(); err == nil && len(orphans) > 0 {
			for _, u := range orphans {
				log.Printf("[Warning] Akun aktif tanpa NIK (tidak bisa login sampai diberi NIK di menu Users): id=%d name=%q email=%q", u.ID, u.Name, u.Email)
			}
		}
	}

	app := fiber.New(fiber.Config{
		AppName: cfg.AppName,
		// Default Fiber 4MB — terlalu kecil untuk batas yang dijanjikan
		// handler upload: foto/slide 5MB dan impor Excel 10MB. 12MB memberi
		// ruang untuk overhead multipart; validasi ukuran per-jenis tetap
		// dilakukan di masing-masing handler.
		BodyLimit: 12 << 20,
	})

	app.Use(recover.New())
	app.Use(logger.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins:     []string{cfg.CORSAllowedOrigins},
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization"},
		AllowCredentials: true,
	}))

	// Health check endpoint
	app.Get("/health", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status":  "ok",
			"service": cfg.AppName,
			"env":     cfg.AppEnv,
		})
	})

	// Initialize Fingerprint Worker
	var fpWorker *worker.FingerprintWorker
	if db != nil {
		fpRepo := repository.NewFingerprintRepo(db)
		attRepo := repository.NewAttendanceRepo(db)
		fpWorker = worker.NewFingerprintWorker(fpRepo, attRepo)

		if cfg.FingerprintEnabled {
			syncInterval := time.Duration(cfg.FingerprintSyncIntervalSec) * time.Second
			if syncInterval <= 0 {
				syncInterval = 60 * time.Second
			}
			fpWorker.Start(syncInterval)
			defer fpWorker.Stop()
			log.Printf("[Server] Fingerprint worker started (polling every %v).", syncInterval)
		} else {
			log.Println("[Server] Fingerprint worker disabled (FINGERPRINT_ENABLED=false).")
		}
	}

	// Penarikan FTW terjadwal dari database wearable (public.summaries).
	// Gagal konek ke sumber TIDAK boleh menjatuhkan server: FTW manual dan
	// seluruh modul lain tetap harus jalan.
	if db != nil && cfg.FTWSyncEnabled {
		srcDB, err := database.NewFTWSourceDB(cfg)
		if err != nil {
			log.Printf("[Warning] Sinkronisasi FTW dimatikan: %v", err)
		} else {
			ftwSync := worker.NewFTWSyncWorker(
				cfg,
				repository.NewFTWSourceRepo(srcDB),
				repository.NewFTWRepo(db),
				repository.NewFTWSyncStateRepo(db),
				repository.NewSettingsRepo(db),
			)
			ftwSync.Start()
			defer ftwSync.Stop()
		}
	} else if db != nil {
		log.Println("[Server] Sinkronisasi FTW nonaktif (FTW_SYNC_ENABLED=false).")
	}

	// Setup all API v1 routes with GORM DB
	router.SetupRoutes(app, cfg, db, fpWorker)

	// Serve uploaded files (photos, rosters, etc.) statically
	app.Use("/uploads", static.New(cfg.UploadDir))

	log.Printf("Server starting on port %s", cfg.AppPort)
	if err := app.Listen(":" + cfg.AppPort); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
