package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/lzylipu/ikuaiview/internal/collector"
	"github.com/lzylipu/ikuaiview/internal/config"
	"github.com/lzylipu/ikuaiview/internal/httpapi"
	"github.com/lzylipu/ikuaiview/internal/ikuai"
	"github.com/lzylipu/ikuaiview/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()
	// First boot: persist the environment-derived settings so the configuration
	// page shows the connection that the collector is actually using.
	if _, err := config.LoadSettings(cfg.SettingsPath()); err != nil {
		if saveErr := config.SaveSettings(cfg.SettingsPath(), cfg.Settings); saveErr != nil {
			logger.Warn("persist initial settings", "error", saveErr)
		}
	}
	store, err := storage.Open(cfg.DatabasePath())
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	defer store.Close()

	collect := collector.New(store, logger)
	var mu sync.Mutex
	apply := func(settings config.Settings) {
		mu.Lock()
		defer mu.Unlock()
		runtime := collector.Runtime{
			Interval:   settings.PollEvery(),
			ProbeEvery: settings.ProbeEvery(),
			GoodMS:     settings.LatencyGoodMS,
			PoorMS:     settings.LatencyPoorMS,
		}
		for _, target := range settings.ProbeTargets {
			runtime.Targets = append(runtime.Targets, ikuai.ProbeTarget{
				Name: target.Name, Host: target.Host, Category: target.Category,
				Mode: target.Mode, Port: target.Port, ProbeHost: target.ProbeHost,
			})
		}
		if baseURL := config.RouterURL(settings); baseURL != "" {
			client, err := ikuai.NewClient(baseURL, settings.RouterUsername, settings.RouterPassword, settings.AcceptInvalidCerts, cfg.SessionTTL)
			if err != nil {
				logger.Error("create iKuai client", "error", err)
			} else {
				runtime.Backend = ikuai.NewBackend(client)
			}
		} else {
			logger.Warn("iKuai connection is not configured; open /admin to configure it")
		}
		collect.Configure(runtime)
	}
	apply(cfg.Settings)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	collect.Start(ctx)

	mux := http.NewServeMux()
	api := httpapi.New(collect, store, cfg.SettingsPath(), cfg.DataDir, cfg.DatabasePath())
	api.SetApplier(apply)
	api.Register(mux)
	api.AttachAssets(mux, cfg.AssetDir)
	server := &http.Server{
		Addr:              cfg.ListenAddress,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info("iKuaiView started", "listen", cfg.ListenAddress, "data_dir", cfg.DataDir)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server", "error", err)
			cancel()
		}
	}()
	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = server.Shutdown(shutdownCtx)
}
