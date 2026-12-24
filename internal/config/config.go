package config

import (
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config contains all the configurations.
type Config struct {
	Port string

	IsProduction bool

	DbURL         string
	MigrationsDir string

	TMSBaseURL string
	TMSAPIKey  string
}

// Load fetches all the configurations and returns all of it as a config struct.
func Load() *Config {

	if err := godotenv.Load(); err != nil {
		log.Println("Using system environment variables")
	}

	cfg := Config{
		Port: getEnv("PORT"),

		IsProduction: envBool("IS_PRODUCTION"),

		DbURL:         getEnv("DB_URL"),
		MigrationsDir: "internal/store/migrations",

		TMSBaseURL: getEnv("TMS_BASE_URL"),
		TMSAPIKey:  getEnv("TMS_API_KEY"),
	}

	return &cfg
}

// getEnv takes a key and loads that environment variable.
func getEnv(key string) string {
	value := os.Getenv(key)

	if value == "" {
		log.Fatalf("%s environment variable cannot be empty", key)
	}

	return value
}

// EnvBool converts environment variable to boolean.
func envBool(key string) bool {
	val := getEnv(key)

	boolVal, err := strconv.ParseBool(strings.TrimSpace(val))
	if err != nil {
		log.Fatalf("error while converting %s environment variable to boolean", key)
	}

	return boolVal
}
