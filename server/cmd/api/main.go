// Command api runs the concert ticket booking HTTP API.
//
// The general API information below, and the comments above each handler, are
// what swag builds server/docs from. Run "go generate ./cmd/api" after changing
// them.
//
//	@title			Global Concert Ticket Booking API
//	@version		1.0
//	@description	Browse concerts and book tickets. Errors are {"error":{"code","message"}}; an unexpected one is 500 INTERNAL_ERROR.
//	@BasePath		/
//
//	@securityDefinitions.apikey	AdminLoginKey
//	@in							header
//	@name						Authorization
//	@description				"Bearer " followed by ADMIN_LOGIN_KEY. Admin routes return 404 when ADMIN_LOGIN_KEY is unset or shorter than 12 characters.
package main

//go:generate go run github.com/swaggo/swag/cmd/swag@v1.16.4 init -d ../.. -g cmd/api/main.go -o ../../docs --outputTypes go,json

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // event time zones, without relying on the container's zone files

	"concert-booking/server/internal/booking"
	"concert-booking/server/internal/config"
	"concert-booking/server/internal/database"
	"concert-booking/server/internal/event"
	"concert-booking/server/internal/httpapi"
	"concert-booking/server/internal/notification"
	"concert-booking/server/internal/tasks"
)

// emailSendDelay imitates the time an email provider takes.
const emailSendDelay = 200 * time.Millisecond

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.RunMigrations {
		if err := database.Migrate(ctx, pool, logger); err != nil {
			return err
		}
	}

	events := event.NewService(event.NewRepository(pool))
	bookings := booking.NewService(booking.NewRepository(pool), booking.LocalSimulator{})
	router := httpapi.NewRouter(httpapi.Deps{
		Logger: logger,
		DB:     pool,
		Controllers: []httpapi.Controller{
			event.NewController(events, logger),
			booking.NewController(bookings, logger),
		},
		AdminControllers: []httpapi.Controller{
			event.NewAdminController(event.NewAdminService(event.NewAdminRepository(pool), time.Now), logger),
			booking.NewAdminController(booking.NewAdminService(booking.NewAdminRepository(pool)), logger),
		},
		AdminLoginKey: cfg.AdminLoginKey,
		CORSOrigins:   cfg.CORSAllowedOrigins,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	worker := tasks.NewWorker(tasks.NewRepository(pool), logger, tasks.Options{})
	sender := notification.Simulator{Logger: logger, Delay: emailSendDelay, FailureRate: cfg.EmailFailureRate}
	if err := worker.Register(tasks.BookingConfirmationEmail,
		notification.ConfirmationHandler(notification.NewRepository(pool), sender)); err != nil {
		return err
	}
	if cfg.WorkerEnabled {
		worker.Start(ctx)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	var serveErr error
	select {
	case serveErr = <-errCh:
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// Stop both before the deferred pool.Close. They share the shutdown window.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- worker.Stop(shutdownCtx) }()
	return errors.Join(serveErr, srv.Shutdown(shutdownCtx), <-stopped)
}
