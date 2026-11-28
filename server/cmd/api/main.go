// Command api runs the One-Prompt REST API.
//
//	api              serve HTTP (runs pending migrations first unless AUTO_MIGRATE=false)
//	api migrate      apply pending migrations and exit
//	api healthcheck  GET /health on the local server (for Docker HEALTHCHECK)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/httpapi"
	"github.com/LakshyaBagani/One-Prompt/server/internal/mail"
	"github.com/LakshyaBagani/One-Prompt/server/internal/media"
	"github.com/LakshyaBagani/One-Prompt/server/internal/oauth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/outbound"
	"github.com/LakshyaBagani/One-Prompt/server/internal/publish"
	"github.com/LakshyaBagani/One-Prompt/server/internal/scheduler"
	"github.com/LakshyaBagani/One-Prompt/server/migrations"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "healthcheck" {
		return healthcheck()
	}
	if err := config.LoadDotEnv(".env"); err != nil {
		return fmt.Errorf("read .env: %w", err)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg)
	if err := cfg.Validate(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "migrate":
		applied, err := migrate(ctx, cfg, log)
		if err != nil {
			return err
		}
		log.Info("migrations complete", "applied", len(applied))
		return nil
	case "serve":
	default:
		return fmt.Errorf("unknown command %q (use: serve, migrate)", cmd)
	}

	if cfg.AutoMigrate {
		if _, err := migrate(ctx, cfg, log); err != nil {
			return err
		}
	}

	pool, err := db.ConnectWith(ctx, cfg.DatabaseURL, db.PoolOptions{MaxConns: int32(cfg.DBMaxConns), ExecMode: cfg.DBQueryExecMode})
	if err != nil {
		return err
	}
	defer pool.Close()
	log.Info("database connected", "pooler", db.IsTransactionPooler(cfg.DatabaseURL), "max_conns", pool.Config().MaxConns,
		"exec_mode", pool.Config().ConnConfig.DefaultQueryExecMode.String())

	store := db.NewStore(pool)
	tokens := auth.NewTokens(cfg.JWTSecret)
	httpClient := outbound.NewClient(cfg.MockProvidersURL, 60*time.Second)
	if cfg.MockProvidersURL != "" {
		log.Warn("MOCK_PROVIDERS_URL is set: all platform and AI calls go to the mock", "url", cfg.MockProvidersURL)
	}
	oauthClient := oauth.NewClient(cfg, httpClient, tokens)
	mediaStore := &media.Store{Dir: cfg.UploadsDir, BaseURL: cfg.PublicBaseURL}
	publisher := &publish.Service{
		Store: store, OAuth: oauthClient, HTTP: httpClient, Media: mediaStore, Cfg: cfg, Log: log,
		PollInterval: 2 * time.Second, PollTimeout: 90 * time.Second,
	}
	aiClient := ai.NewClient(ai.Config{
		OpenRouterKey: cfg.OpenRouterAPIKey, OpenRouterModel: cfg.OpenRouterModel,
		OpenAIKey: cfg.OpenAIAPIKey, OpenAIModel: cfg.OpenAIModel,
		Referer: cfg.ClientURL, ReasoningEffort: cfg.AIReasoningEffort,
		Timeout: cfg.AITimeout, MaxRetries: cfg.AIMaxRetries,
	}, outbound.NewClient(cfg.MockAIURL, cfg.AITimeout+10*time.Second))
	aiEngine := &ai.Engine{Model: aiClient, Log: log.With("component", "ai"), FactCheckEffort: cfg.AIFactCheckEffort}
	logStartup(log, cfg, aiClient)

	api := &httpapi.Server{
		Cfg: cfg, Store: store, Tokens: tokens,
		Mail:  mail.New(mail.SMTPConfig{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.SenderEmail}, cfg.DevLogEmailCodes && !cfg.IsProduction(), log),
		OAuth: oauthClient, Publisher: publisher, AI: aiClient, Engine: aiEngine, Media: mediaStore, Log: log,
	}
	if !mail.Available(api.Mail) {
		log.Warn("email not configured: sign-up, verification codes and password reset by email are unavailable (set SMPT_USER, SMPT_PASSWORD and SENDER_EMAIL)")
	}
	if cfg.IsProduction() && len(cfg.CORSOrigins) == 0 {
		log.Warn("CORS_ORIGINS is empty in production: every origin is allowed with credentials; set it to the frontend origin")
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port, // every interface (0.0.0.0 and ::), as Render requires
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // large uploads
		WriteTimeout:      5 * time.Minute, // Threads/Instagram wait for media processing
		IdleTimeout:       2 * time.Minute,
	}

	var wg sync.WaitGroup
	bgCtx, cancelBg := context.WithCancel(context.Background())
	defer cancelBg()
	if cfg.SchedulerEnabled {
		sched := &scheduler.Scheduler{
			Store: store, Publisher: publisher, Log: log.With("component", "scheduler"),
			Interval: cfg.SchedulerInterval, Batch: cfg.SchedulerBatch, MaxAttempts: cfg.SchedulerMaxAttempts,
		}
		maint := &scheduler.Maintenance{Store: store, Service: publisher, Media: mediaStore, Log: log.With("component", "maintenance"), Interval: cfg.MaintenanceInterval}
		wg.Add(2)
		go func() { defer wg.Done(); sched.Run(bgCtx) }()
		go func() { defer wg.Done(); maint.Run(bgCtx) }()
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", srv.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			cancelBg()
			wg.Wait()
			return err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown", "err", err)
	}
	cancelBg() // stop claiming new posts; in-flight publishes finish first
	wg.Wait()
	log.Info("stopped")
	return nil
}

// migrate applies pending migrations over DIRECT_URL when it is set. The
// migrator holds a session-level advisory lock for the whole run, which a
// transaction pooler (Neon's PgBouncer) cannot keep on one server session.
func migrate(ctx context.Context, cfg *config.Config, log *slog.Logger) ([]string, error) {
	url := cfg.DatabaseURL
	if cfg.DirectURL != "" {
		url = cfg.DirectURL
	} else if db.IsTransactionPooler(url) {
		log.Warn("migrating through a transaction pooler; set DIRECT_URL to the direct connection so the migration lock holds")
	}
	pool, err := db.ConnectWith(ctx, url, db.PoolOptions{MaxConns: 2, ExecMode: cfg.DBQueryExecMode})
	if err != nil {
		return nil, fmt.Errorf("migration connection: %w", err)
	}
	defer pool.Close()
	return db.Migrate(ctx, pool, migrations.FS, log)
}

func newLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if strings.ToLower(cfg.LogFormat) == "text" {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	l := slog.New(h)
	slog.SetDefault(l)
	return l
}

// logStartup reports which integrations are configured, never their values.
func logStartup(log *slog.Logger, cfg *config.Config, aiClient *ai.Client) {
	apps := map[string]config.OAuthApp{"linkedin": cfg.LinkedIn, "twitter": cfg.X, "threads": cfg.Threads, "instagram": cfg.Instagram, "reddit": cfg.Reddit}
	var missing []string
	for name, app := range apps {
		if !app.Configured() {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		log.Warn("OAuth apps not configured; connecting these platforms will fail", "platforms", strings.Join(missing, ","))
	}
	if p := aiClient.ProviderName(); p != "" {
		log.Info("AI drafting enabled", "provider", p, "model", aiClient.DefaultModel(), "reasoning_effort", cfg.AIReasoningEffort)
	} else {
		log.Warn("AI drafting disabled: set OPENROUTER_API_KEY or OPENAI_API_KEY")
	}
}

// healthcheck exits non-zero unless the local server answers /health with 200.
func healthcheck() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health returned %d", resp.StatusCode)
	}
	return nil
}
