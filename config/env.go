package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

var (
	ErrNotConfigured = errors.New("variabel TEST_* belum diset")
	ErrUnsafeTarget  = errors.New("target test tidak aman")
)

type Env struct {
	AppPort            int
	AppTimezone        string
	DbUrl              string
	JwtSecret          string
	JwtTtlMinutes      int
	JwtRefreshSecret   string
	JwtRefreshTtlHours int
	AdminName          string
	AdminEmail         string
	AdminPassword      string
	RedisAddr          string
	RedisDb            int
	MongoUri           string
	MongoDb            string
	WorkerConcurrency  int
	TestApiUrl         string
	TestDbUrl          string
	TestRedisAddr      string
	TestRedisDb        string
	TestMongoUri       string
	TestMongoDb        string
	TestAdminEmail     string
	TestAdminPassword  string
}

func LoadEnv() (Env, error) {
	_ = godotenv.Load()

	values := map[string]string{}
	var missing []string
	for _, key := range []string{
		"APP_PORT",
		"APP_TIMEZONE",
		"DB_URL",
		"JWT_SECRET",
		"JWT_TTL_MINUTES",
		"JWT_REFRESH_SECRET",
		"JWT_REFRESH_TTL_HOURS",
		"ADMIN_NAME",
		"ADMIN_EMAIL",
		"ADMIN_PASSWORD",
		"REDIS_ADDR",
		"REDIS_DB",
		"MONGO_URI",
		"MONGO_DB",
		"WORKER_CONCURRENCY",
		"TEST_API_URL",
		"TEST_DB_URL",
		"TEST_REDIS_ADDR",
		"TEST_REDIS_DB",
		"TEST_MONGO_URI",
		"TEST_MONGO_DB",
		"TEST_ADMIN_EMAIL",
		"TEST_ADMIN_PASSWORD",
	} {
		values[key] = strings.TrimSpace(GetEnv(key, key))
		if values[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return Env{}, fmt.Errorf("%w: %s", ErrNotConfigured, strings.Join(missing, ", "))
	}

	return Env{
		AppPort:            GetEnvInt("APP_PORT", 8080),
		AppTimezone:        GetEnv("APP_TIMEZONE", ""),
		DbUrl:              GetEnv("DB_URL", ""),
		JwtSecret:          GetEnv("JWT_SECRET", ""),
		JwtTtlMinutes:      GetEnvInt("JWT_TTL_MINUTES", 10),
		JwtRefreshSecret:   GetEnv("JWT_REFRESH_SECRET", ""),
		JwtRefreshTtlHours: GetEnvInt("JWT_REFRESH_TTL_HOURS", 10),
		AdminName:          GetEnv("ADMIN_NAME", ""),
		AdminEmail:         GetEnv("ADMIN_EMAIL", ""),
		AdminPassword:      GetEnv("ADMIN_PASSWORD", ""),
		RedisAddr:          GetEnv("REDIS_ADDR", ""),
		RedisDb:            GetEnvInt("REDIS_DB", 15),
		MongoUri:           GetEnv("MONGO_URI", ""),
		MongoDb:            GetEnv("MONGO_DB", ""),
		WorkerConcurrency:  GetEnvInt("WORKER_CONCURRENCY", 5),
		TestApiUrl:         GetEnv("TEST_API_URL", ""),
		TestDbUrl:          GetEnv("TEST_DB_URL", ""),
		TestRedisAddr:      GetEnv("TEST_REDIS_ADDR", ""),
		TestRedisDb:        GetEnv("TEST_REDIS_DB", ""),
		TestMongoUri:       GetEnv("TEST_MONGO_URI", ""),
		TestMongoDb:        GetEnv("TEST_MONGO_DB", ""),
		TestAdminEmail:     GetEnv("TEST_ADMIN_EMAIL", ""),
		TestAdminPassword:  GetEnv("TEST_ADMIN_PASSWORD", ""),
	}, nil
}

// findEnvFile mengembalikan path .env terdekat antara folder kerja dan root
// modul.
func findEnvFile() (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	root, hasModule := moduleRoot(dir)
	if !hasModule {
		root = dir
	}

	for {
		candidate := filepath.Join(dir, ".env")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
		if dir == root {
			return "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// moduleRoot mencari folder terdekat ke atas yang berisi go.mod.
func moduleRoot(start string) (string, bool) {
	for dir := start; ; {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// GetEnv membaca variabel environment, atau fallback bila kosong.
func GetEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}

// GetEnvInt membaca variabel environment sebagai integer, atau fallback
// bila kosong atau bukan angka.
func GetEnvInt(key string, fallback int) int {
	value, err := strconv.Atoi(GetEnv(key, ""))
	if err != nil {
		return fallback
	}
	return value
}
