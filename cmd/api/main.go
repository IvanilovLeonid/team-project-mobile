package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"hotel/mobile/app"
	"hotel/mobile/internal/auth"
	"hotel/mobile/internal/booking"
	"hotel/mobile/internal/platform"
	"hotel/mobile/migrations"
)

const (
	loginRateLimit  = 5
	loginRateWindow = 15 * time.Minute
)

func main() {
	logger := newLogger()
	var err error
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			err = runServe(logger)
		case "migrate":
			err = runMigrate(logger)
		case "admin":
			err = runAdmin(logger, os.Args[2:])
		default:
			err = fmt.Errorf("unknown command %q (expected serve, migrate or admin)", os.Args[1])
		}
	} else {
		err = runServe(logger)
	}
	if err != nil {
		logger.Error("command_failed", "error", err)
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger() *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if len(groups) == 0 {
				switch attr.Key {
				case slog.TimeKey:
					attr.Key = "ts"
				case slog.MessageKey:
					attr.Key = "message"
				}
			}
			return attr
		},
	})
	return slog.New(handler)
}

func runServe(logger *slog.Logger) error {
	cfg, err := platform.LoadConfig()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := openPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := platform.RunMigrations(ctx, pool, migrations.FS, logger)
	if err != nil {
		return err
	}
	logger.Info("migrations_checked", "newly_applied", len(applied))

	repo := auth.NewPostgres(pool)
	sessions := auth.NewSessionService(repo, cfg.SessionTTL, time.Now)
	handler := auth.NewHandler(repo, sessions, auth.HandlerOptions{
		CookieSecure:   cfg.CookieSecure,
		AllowedOrigins: cfg.AllowedOrigins,
		Logger:         logger,
		Limiter:        platform.NewRateLimiter(loginRateLimit, loginRateWindow),
		Now:            time.Now,
	})

	mux := http.NewServeMux()
	mux.Handle("GET /healthz", platform.HealthHandler())
	mux.Handle("GET /readyz", platform.ReadinessHandler(pool.Ping, 2*time.Second))
	app.RegisterRoutes(mux)
	handler.RegisterRoutes(mux)
	booking.RegisterRoutes(mux, pool, sessions, cfg.AllowedOrigins, time.Now)

	root := platform.Chain(
		mux,
		platform.RequestIDMiddleware,
		platform.LoggingMiddleware(logger),
		platform.SecurityHeadersMiddleware(cfg.CookieSecure),
		platform.RecoveryMiddleware(logger),
		platform.BodyLimitMiddleware(platform.DefaultBodyLimit),
	)

	server := &http.Server{
		Addr:              cfg.Addr,
		Handler:           root,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http_server_started", "addr", cfg.Addr, "cookie_secure", cfg.CookieSecure)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("shutdown_signal_received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}

func runMigrate(logger *slog.Logger) error {
	cfg, err := platform.LoadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := openPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := platform.RunMigrations(ctx, pool, migrations.FS, logger)
	if err != nil {
		return err
	}
	logger.Info("migrations_complete", "newly_applied", len(applied))
	return nil
}

func runAdmin(logger *slog.Logger, args []string) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("usage: api admin create --email <email>")
	}
	flags := flag.NewFlagSet("admin create", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	emailFlag := flags.String("email", "", "email of the administrator")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if strings.TrimSpace(*emailFlag) == "" {
		return errors.New("--email is required")
	}
	email, err := auth.NormalizeEmail(*emailFlag)
	if err != nil {
		return fmt.Errorf("invalid email: %w", err)
	}

	// The password is read from stdin only: never from argv or the environment,
	// where it would leak into process listings, shell history and logs.
	fmt.Fprint(os.Stderr, "Password (input is not hidden): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, os.ErrClosed) && line == "" {
		return fmt.Errorf("read password: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}

	cfg, err := platform.LoadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := openPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	if _, err := platform.RunMigrations(ctx, pool, migrations.FS, logger); err != nil {
		return err
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	id, err := auth.NewID()
	if err != nil {
		return err
	}
	user := auth.User{
		ID:           id,
		Email:        email,
		PasswordHash: hash,
		Role:         auth.RoleAdmin,
		CreatedAt:    time.Now().UTC(),
	}
	repo := auth.NewPostgres(pool)
	if err := repo.CreateUser(ctx, user); err != nil {
		return err
	}
	_ = repo.AppendAudit(ctx, auth.AuditEntry{
		ActorID:   &id,
		Action:    "admin.create",
		Entity:    "user",
		EntityID:  &id,
		CreatedAt: time.Now().UTC(),
	})
	fmt.Fprintf(os.Stderr, "admin created: %s\n", email)
	return nil
}

func openPool(ctx context.Context, cfg platform.Config) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database is not reachable: %w", err)
	}
	return pool, nil
}
