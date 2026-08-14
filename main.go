package main

import (
	"broodis-affiliate-analytics-system/config"
	"broodis-affiliate-analytics-system/database"
	"broodis-affiliate-analytics-system/router"
	"log"
	"net/http"
	"time"
)

func main() {
	cfg := config.Load()

	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	if cfg.AutoMigrate {
		if err := database.Migrate(db); err != nil {
			log.Fatalf("database migration failed: %v", err)
		}
	}
	if cfg.SeedData {
		if err := database.SeedDefaults(db, cfg); err != nil {
			log.Fatalf("database seed failed: %v", err)
		}
	}

	app := router.New(db, cfg)

	// Ganti app.Run() dengan http.Server manual agar timeout-nya bisa dikustomisasi
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      app,
		ReadTimeout:  5 * time.Minute, // Beri waktu baca/upload request hingga 5 menit
		WriteTimeout: 5 * time.Minute, // Beri waktu tulis respons hingga 5 menit
	}

	log.Printf("BROODIS Affiliate Analytics API listening on :%s", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server stopped: %v", err)
	}
}
