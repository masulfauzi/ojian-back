// Package main adalah entry point server Exam API.
//
//	@title						Exam API
//	@version					1.0
//	@description				Backend aplikasi ujian online multi-sekolah.
//	@BasePath					/api/v1
//	@schemes					http https
//	@securityDefinitions.apikey	BearerAuth
//	@in							header
//	@name						Authorization
//	@description				Isi dengan "Bearer <access_token>".
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // data zona waktu tertanam agar time.LoadLocation jalan di container minimal

	_ "github.com/masulfauzi/ojian-back/docs"
	"github.com/masulfauzi/ojian-back/internal/app"
	"github.com/masulfauzi/ojian-back/internal/config"
	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("aplikasi berhenti", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := database.Connect(cfg.DB, cfg.App.IsProduction())
	if err != nil {
		return err
	}
	defer func() {
		if err := database.Close(db); err != nil {
			logger.Error("menutup database", slog.String("error", err.Error()))
		}
	}()

	store, err := storage.NewMinIO(context.Background(), cfg.Storage)
	if err != nil {
		return err
	}

	server, jobs := app.New(cfg, db, store, logger)
	for _, j := range jobs {
		j.Start(context.Background())
	}
	defer func() {
		for _, j := range jobs {
			j.Stop()
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server berjalan", slog.String("port", cfg.App.Port), slog.String("env", cfg.App.Env))
		errCh <- server.Listen(":" + cfg.App.Port)
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return err
	case sig := <-quit:
		logger.Info("mematikan server", slog.String("signal", sig.String()))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.ShutdownWithContext(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
