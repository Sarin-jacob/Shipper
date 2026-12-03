// backend/internal/config.go
package internal

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application settings
type Config struct {
	Port         string
	DBPath       string
	RegistryURL  string
	PollInterval time.Duration
	DataDir      string
	StaticDir    string
	RegistryContainer string
	// MaxConcurrentBuilds caps how many builds run at once across all projects.
	MaxConcurrentBuilds int
	// BuildTimeout kills a docker build that runs longer than this.
	BuildTimeout time.Duration
	// PushRegistry, if set, is the address the host Docker daemon pushes to instead of
	// RegistryURL (e.g. "localhost:5000"), so pushes skip any reverse proxy in front of
	// the registry. Images are still named and pulled as RegistryURL/<name>.
	PushRegistry string
	// RegistryAPI, if set, is the base URL Shipper itself uses for registry API calls
	// such as deleting tags (e.g. "http://oci_registry:5000"). Default: https://RegistryURL.
	RegistryAPI string
}

// PushRef rewrites an image reference on RegistryURL to the push registry.
// References on any other registry are returned unchanged.
func (c Config) PushRef(ref string) string {
	if c.PushRegistry == "" || c.PushRegistry == c.RegistryURL {
		return ref
	}
	if rest, ok := strings.CutPrefix(ref, c.RegistryURL+"/"); ok {
		return c.PushRegistry + "/" + rest
	}
	return ref
}

// RegistryAPIBase is the base URL for registry HTTP API calls, without a trailing slash.
func (c Config) RegistryAPIBase() string {
	if c.RegistryAPI != "" {
		return strings.TrimRight(c.RegistryAPI, "/")
	}
	return "https://" + c.RegistryURL
}

// LoadConfig parses environment variables and returns a populated Config
func LoadConfig() Config {
	return Config{
		Port:         getEnv("SHIPPER_PORT", "8080"),
		DBPath:       getEnv("SHIPPER_DB_PATH", "./data/shiper.db"),
		RegistryURL:  getEnv("SHIPPER_REGISTRY", "localhost:8000"),
		PollInterval: getEnvDuration("SHIPPER_POLL_INTERVAL", 1*time.Hour),
		DataDir:      getEnv("SHIPPER_DATA_DIR", "./data"),
		StaticDir:    getEnv("SHIPPER_STATIC_DIR", "./static"),
		RegistryContainer: getEnv("SHIPPER_REGISTRY_CONTAINER", "shipper_registry"),
		MaxConcurrentBuilds: getEnvInt("SHIPPER_MAX_CONCURRENT_BUILDS", 1),
		BuildTimeout:        getEnvDuration("SHIPPER_BUILD_TIMEOUT", 30*time.Minute),
		PushRegistry:        getEnv("SHIPPER_PUSH_REGISTRY", ""),
		RegistryAPI:         getEnv("SHIPPER_REGISTRY_API", ""),
	}
}

// getEnvInt parses a positive integer from env or returns the fallback
func getEnvInt(key string, fallback int) int {
	if value, exists := os.LookupEnv(key); exists {
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

// getEnv fetches a string from env or returns the fallback
func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

// getEnvDuration parses a duration from env or returns the fallback
func getEnvDuration(key string, fallback time.Duration) time.Duration {
	if value, exists := os.LookupEnv(key); exists {
		d, err := time.ParseDuration(value)
		if err == nil {
			return d
		}
	}
	return fallback
}