// Package config reads the server configuration from environment variables.
// Variable names match the old Node server (including MY_SERCET_KEY and
// SMPT_USER/SMPT_PASSWORD) so an existing .env keeps working.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// OAuthApp is one platform's OAuth client registration.
type OAuthApp struct {
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

// Configured reports whether the app has a client ID and redirect URI.
func (a OAuthApp) Configured() bool { return a.ClientID != "" && a.RedirectURI != "" }

type Config struct {
	Port        string
	Env         string // NODE_ENV: "production" switches cookies to SameSite=None; Secure
	DatabaseURL string
	// DirectURL is a direct (unpooled) connection used for migrations,
	// which need a session-level advisory lock that a transaction pooler
	// cannot hold. Empty means migrate over DatabaseURL.
	DirectURL string
	// DBMaxConns caps the pool (DB_MAX_CONNS, default 5). A pooler such as
	// Neon's PgBouncer multiplexes many clients, so each instance keeps a
	// small pool.
	DBMaxConns int
	// DBQueryExecMode is the pgx query exec mode (DB_QUERY_EXEC_MODE);
	// "auto" picks one that works through a transaction pooler.
	DBQueryExecMode string
	JWTSecret       string
	CORSOrigins     []string // empty = reflect any origin (the Node behaviour)
	PublicBaseURL   string   // where /uploads is reachable from the internet (Threads/Instagram fetch media from it)
	ClientURL       string   // frontend origin, used in password-reset links
	UploadsDir      string
	AutoMigrate     bool
	TrustProxy      bool

	LinkedIn  OAuthApp
	X         OAuthApp
	Threads   OAuthApp
	Instagram OAuthApp
	Reddit    OAuthApp

	RedditUserAgent       string
	InstagramGraphVersion string
	ThreadsGraphVersion   string

	SMTPHost         string
	SMTPPort         int
	SMTPUser         string
	SMTPPassword     string
	SenderEmail      string
	DevLogEmailCodes bool

	OpenRouterAPIKey string
	OpenRouterModel  string
	OpenAIAPIKey     string
	OpenAIModel      string
	// AIReasoningEffort is the reasoning effort for writing and fix passes
	// (default "none": the benchmark found it 4x faster to the first
	// variant with the fact check at "low" keeping faithfulness); empty
	// uses the model default.
	AIReasoningEffort string
	// AIFactCheckEffort is the reasoning effort of the fact check, which
	// needs more than the writing does (default "low").
	AIFactCheckEffort string
	AITimeout         time.Duration // one model call attempt
	AIMaxRetries      int           // retries of temporary provider failures
	// AI drafts allowed per user in a rolling 24 hours, by plan. Each
	// platform drafted, regenerated or rewritten counts as one.
	AIDailyLimitFree int
	AIDailyLimitPro  int

	SchedulerEnabled     bool
	SchedulerInterval    time.Duration
	SchedulerBatch       int
	SchedulerMaxAttempts int
	MaintenanceInterval  time.Duration

	AuthRateLimitPerMinute int
	AIRateLimitPerMinute   int

	// MockProvidersURL rewrites every outbound call to a social/AI provider
	// to <url>/<original-host><path>. Development and tests only; refused
	// when NODE_ENV=production.
	MockProvidersURL string
	// MockAIURL does the same for the AI providers only (kept separate so
	// a dev run can use real AI drafts with mocked social platforms).
	MockAIURL string

	LogLevel  string
	LogFormat string
}

// IsProduction mirrors the Node check process.env.NODE_ENV === 'production'.
func (c *Config) IsProduction() bool { return c.Env == "production" }

// Load reads the configuration from the environment.
func Load() (*Config, error) {
	c := &Config{
		Port:            get("PORT", "3000"),
		Env:             get("NODE_ENV", "development"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		DirectURL:       first(os.Getenv("DIRECT_URL"), os.Getenv("DATABASE_DIRECT_URL")),
		DBQueryExecMode: get("DB_QUERY_EXEC_MODE", "auto"),
		JWTSecret:       first(os.Getenv("MY_SERCET_KEY"), os.Getenv("JWT_SECRET")),
		CORSOrigins:     splitList(os.Getenv("CORS_ORIGINS")),
		PublicBaseURL:   strings.TrimRight(get("PUBLIC_BASE_URL", "http://localhost:3000"), "/"),
		ClientURL:       strings.TrimRight(get("CLIENT_URL", "http://localhost:8080"), "/"),
		UploadsDir:      get("UPLOADS_DIR", "uploads"),
		AutoMigrate:     getBool("AUTO_MIGRATE", true),
		TrustProxy:      getBool("TRUST_PROXY", false),

		LinkedIn:  OAuthApp{os.Getenv("CLIENT_ID"), os.Getenv("CLIENT_SECRET"), os.Getenv("LINKEDIN_REDIRECT_URI")},
		X:         OAuthApp{os.Getenv("X_CLIENT_ID"), os.Getenv("X_CLIENT_SECRET"), os.Getenv("X_REDIRECT_URI")},
		Threads:   OAuthApp{os.Getenv("THREADS_APP_ID"), os.Getenv("THREADS_APP_SECRET"), os.Getenv("THREADS_REDIRECT_URI")},
		Instagram: OAuthApp{os.Getenv("INSTAGRAM_APP_ID"), os.Getenv("INSTAGRAM_APP_SECRET"), os.Getenv("INSTAGRAM_REDIRECT_URI")},
		Reddit:    OAuthApp{os.Getenv("REDDIT_CLIENT_ID"), os.Getenv("REDDIT_CLIENT_SECRET"), os.Getenv("REDDIT_REDIRECT_URI")},

		RedditUserAgent:       get("REDDIT_USER_AGENT", "web:oneprompt:v1.0 (by /u/oneprompt)"),
		InstagramGraphVersion: get("INSTAGRAM_GRAPH_VERSION", "v27.0"),
		ThreadsGraphVersion:   get("THREADS_GRAPH_VERSION", "v1.0"),

		SMTPHost:         get("SMTP_HOST", "smtp-relay.brevo.com"),
		SMTPUser:         first(os.Getenv("SMPT_USER"), os.Getenv("SMTP_USER")),
		SMTPPassword:     first(os.Getenv("SMPT_PASSWORD"), os.Getenv("SMTP_PASSWORD")),
		SenderEmail:      os.Getenv("SENDER_EMAIL"),
		DevLogEmailCodes: getBool("DEV_LOG_EMAIL_CODES", false),

		OpenRouterAPIKey:  first(os.Getenv("OPENROUTER_API_KEY"), os.Getenv("VITE_OPENROUTER_API_KEY")),
		OpenRouterModel:   get("OPENROUTER_MODEL", "openai/gpt-oss-20b:free"),
		OpenAIAPIKey:      os.Getenv("OPENAI_API_KEY"),
		OpenAIModel:       get("OPENAI_MODEL", "gpt-6-luna"),
		AIReasoningEffort: strings.ToLower(get("AI_REASONING_EFFORT", "none")),
		AIFactCheckEffort: strings.ToLower(get("AI_FACTCHECK_EFFORT", "low")),

		SchedulerEnabled: getBool("SCHEDULER_ENABLED", true),

		MockProvidersURL: strings.TrimRight(os.Getenv("MOCK_PROVIDERS_URL"), "/"),
		MockAIURL:        strings.TrimRight(os.Getenv("MOCK_AI_URL"), "/"),

		LogLevel:  get("LOG_LEVEL", "info"),
		LogFormat: get("LOG_FORMAT", "json"),
	}

	var err error
	if c.DBMaxConns, err = getInt("DB_MAX_CONNS", 5); err != nil {
		return nil, err
	}
	if c.SMTPPort, err = getInt("SMTP_PORT", 587); err != nil {
		return nil, err
	}
	if c.SchedulerInterval, err = getDuration("SCHEDULER_INTERVAL", 15*time.Second); err != nil {
		return nil, err
	}
	if c.MaintenanceInterval, err = getDuration("MAINTENANCE_INTERVAL", time.Hour); err != nil {
		return nil, err
	}
	if c.SchedulerBatch, err = getInt("SCHEDULER_BATCH", 10); err != nil {
		return nil, err
	}
	if c.SchedulerMaxAttempts, err = getInt("SCHEDULER_MAX_ATTEMPTS", 3); err != nil {
		return nil, err
	}
	if c.AuthRateLimitPerMinute, err = getInt("AUTH_RATE_LIMIT_PER_MINUTE", 30); err != nil {
		return nil, err
	}
	if c.AIRateLimitPerMinute, err = getInt("AI_RATE_LIMIT_PER_MINUTE", 20); err != nil {
		return nil, err
	}
	if c.AITimeout, err = getDuration("AI_TIMEOUT", 60*time.Second); err != nil {
		return nil, err
	}
	if c.AIMaxRetries, err = getInt("AI_MAX_RETRIES", 2); err != nil {
		return nil, err
	}
	if c.AIDailyLimitFree, err = getInt("AI_DAILY_LIMIT_FREE", 30); err != nil {
		return nil, err
	}
	if c.AIDailyLimitPro, err = getInt("AI_DAILY_LIMIT_PRO", 300); err != nil {
		return nil, err
	}
	if c.AIReasoningEffort == "default" { // leave the choice to the model
		c.AIReasoningEffort = ""
	}
	return c, nil
}

// Validate checks the settings the server cannot start without.
func (c *Config) Validate() error {
	var problems []string
	if c.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL is required")
	}
	if c.JWTSecret == "" {
		problems = append(problems, "MY_SERCET_KEY (JWT secret) is required")
	}
	if (c.MockProvidersURL != "" || c.MockAIURL != "") && c.IsProduction() {
		problems = append(problems, "MOCK_PROVIDERS_URL / MOCK_AI_URL must not be set when NODE_ENV=production")
	}
	if c.DevLogEmailCodes && c.IsProduction() {
		problems = append(problems, "DEV_LOG_EMAIL_CODES must not be set when NODE_ENV=production")
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// LoadDotEnv sets variables from a .env file without overriding variables
// that are already set. A missing file is not an error.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		} else if i := strings.Index(val, " #"); i >= 0 {
			val = strings.TrimSpace(val[:i])
		}
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, val)
		}
	}
	return sc.Err()
}

// prismaOnlyParams are DATABASE_URL query parameters understood by Prisma
// but rejected by Postgres when pgx forwards them as runtime parameters.
var prismaOnlyParams = []string{"schema", "connection_limit", "pool_timeout", "pgbouncer", "statement_cache_size", "socket_timeout"}

// NormalizeDatabaseURL turns a Prisma-style DATABASE_URL into one pgx
// accepts. It returns the cleaned URL and the search_path implied by
// ?schema= (empty when not set).
func NormalizeDatabaseURL(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	q := u.Query()
	schema := q.Get("schema")
	for _, p := range prismaOnlyParams {
		q.Del(p)
	}
	u.RawQuery = q.Encode()
	return u.String(), schema, nil
}

func get(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func getBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func getInt(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return n, nil
}

func getDuration(key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s must be a duration like 15s or 1m", key)
	}
	return d, nil
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimRight(p, "/"))
		}
	}
	return out
}
