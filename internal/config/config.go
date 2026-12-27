package config

import (
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type LLMProviderConfig struct {
	Name           string
	BaseURL        string
	APIKey         string
	Model          string
	InputUSDPer1M  float64
	OutputUSDPer1M float64
}

type Config struct {
	Port          string
	IsProduction  bool
	DbURL         string
	MigrationsDir string

	TMSMode    string // "dellivery" | "simulator"
	TMSBaseURL string
	TMSAPIKey  string

	EncryptionKey     string
	AdminToken        string
	CORSAllowedOrigin string

	ChatAPIRPM       int
	EvalAPIRPM       int
	MaxDailyLLMCalls int

	LLMProviders []LLMProviderConfig
	USDToINR     float64
}

func Load() *Config {
	if err := godotenv.Load(); err != nil {
		log.Println("Using system environment variables")
	}

	cfg := &Config{
		Port:              getEnvDefault("PORT", "8080"),
		IsProduction:      envBoolDefault("IS_PRODUCTION", false),
		DbURL:             getEnv("DB_URL", false),
		MigrationsDir:     getEnvDefault("MIGRATIONS_DIR", "./internal/store/migrations"),
		TMSMode:           strings.ToLower(getEnvDefault("TMS_MODE", "dellivery")),
		TMSBaseURL:        getEnv("TMS_BASE_URL", false),
		TMSAPIKey:         getEnv("TMS_API_KEY", false),
		EncryptionKey:     getEnv("ENCRYPTION_KEY", false),
		AdminToken:        getEnv("ADMIN_TOKEN", false),
		CORSAllowedOrigin: getEnvDefault("CORS_ALLOWED_ORIGIN", "*"),
		ChatAPIRPM:        envIntDefault("CHAT_API_RPM", 20),
		EvalAPIRPM:        envIntDefault("EVAL_API_RPM", 60),
		MaxDailyLLMCalls:  envIntDefault("MAX_DAILY_LLM_CALLS", 400),
		USDToINR:          envFloatDefault("USD_TO_INR", 85.0),
	}

	if cfg.TMSMode == "dellivery" && cfg.TMSAPIKey == "" {
		log.Fatalf("TMS_API_KEY environment variable cannot be empty when TMS_MODE=dellivery")
	}

	// Load ordered LLM provider chain: Primary -> Fallback1 -> Fallback2.
	for _, prefix := range []string{"LLM_PRIMARY", "LLM_FALLBACK1", "LLM_FALLBACK2"} {
		apiKey := getEnv(prefix+"_API_KEY", true)
		baseURL := getEnv(prefix+"_BASE_URL", true)
		model := getEnv(prefix+"_MODEL", true)
		if apiKey == "" || baseURL == "" || model == "" {
			continue
		}
		cfg.LLMProviders = append(cfg.LLMProviders, LLMProviderConfig{
			Name:           getEnvDefault(prefix+"_NAME", strings.ToLower(prefix)),
			BaseURL:        baseURL,
			APIKey:         apiKey,
			Model:          model,
			InputUSDPer1M:  envFloatDefault(prefix+"_INPUT_USD_PER_1M", 0.0),
			OutputUSDPer1M: envFloatDefault(prefix+"_OUTPUT_USD_PER_1M", 0.0),
		})
	}

	if len(cfg.LLMProviders) == 0 {
		log.Fatalf("at least one LLM provider (LLM_PRIMARY_BASE_URL, LLM_PRIMARY_API_KEY, LLM_PRIMARY_MODEL) must be configured")
	}

	return cfg
}

func getEnv(key string, canBeEmpty bool) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" && !canBeEmpty {
		log.Fatalf("%s environment variable cannot be empty", key)
	}
	return value
}

func getEnvDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBoolDefault(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		log.Fatalf("invalid boolean for %s: %v", key, err)
	}
	return b
}

func envIntDefault(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		log.Fatalf("invalid int for %s: %v", key, err)
	}
	return n
}

func envFloatDefault(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		log.Fatalf("invalid float for %s: %v", key, err)
	}
	return f
}
