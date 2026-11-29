package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

type Mode string

const (
	ModeDev  Mode = "dev"
	ModeTest Mode = "test"

	TestRedisDB = 15

	testDatabaseSuffix = "_test"
)

var (
	ErrNotConfigured = errors.New("variabel environment belum diset")
	ErrUnsafeTarget  = errors.New("target test tidak aman")
	ErrInvalidMode   = errors.New("APP_ENV tidak dikenal")
)

type Config struct {
	Mode Mode

	AppPort     int
	AppTimezone string

	DBURL string

	JWTSecret          string
	JWTTTLMinutes      int
	JWTRefreshSecret   string
	JWTRefreshTTLHours int

	AdminName     string
	AdminEmail    string
	AdminPassword string

	RedisAddr string
	RedisDB   int

	MongoURI string
	MongoDB  string

	WorkerConcurrency int
}

func Load() (Config, error) {
	LoadEnv()

	mode := Mode(strings.ToLower(strings.TrimSpace(GetEnv("APP_ENV", string(ModeDev)))))
	switch mode {
	case ModeDev:
		return loadDev(), nil
	case ModeTest:
		err := CheckTestTargets(GetEnv("TEST_DB_URL", ""), GetEnv("TEST_REDIS_DB", ""), GetEnv("TEST_MONGO_DB", ""))
		if err != nil {
			return Config{}, err
		}
		return loadTest(), nil
	}
	return Config{}, fmt.Errorf("%w: %q (pilih %s atau %s)", ErrInvalidMode, string(mode), ModeDev, ModeTest)
}

func loadShared(mode Mode) Config {
	return Config{
		Mode:               mode,
		AppTimezone:        GetEnv("APP_TIMEZONE", "Asia/Jakarta"),
		JWTSecret:          GetEnv("JWT_SECRET", ""),
		JWTTTLMinutes:      GetEnvInt("JWT_TTL_MINUTES", 15),
		JWTRefreshSecret:   GetEnv("JWT_REFRESH_SECRET", ""),
		JWTRefreshTTLHours: GetEnvInt("JWT_REFRESH_TTL_HOURS", 168),
		WorkerConcurrency:  GetEnvInt("WORKER_CONCURRENCY", 5),
		AdminName:          GetEnv("TEST_ADMIN_NAME", ""),
		AdminEmail:         GetEnv("TEST_ADMIN_EMAIL", ""),
		AdminPassword:      GetEnv("TEST_ADMIN_PASSWORD", ""),
	}
}

func loadDev() Config {
	cfg := loadShared(ModeDev)
	cfg.AppPort = GetEnvInt("APP_PORT", 8080)
	cfg.DBURL = GetEnv("DB_URL", "")
	cfg.RedisAddr = GetEnv("REDIS_ADDR", "127.0.0.1:6379")
	cfg.RedisDB = GetEnvInt("REDIS_DB", 0)
	cfg.MongoURI = GetEnv("MONGO_URI", "mongodb://127.0.0.1:27017")
	cfg.MongoDB = GetEnv("MONGO_DB", "ruangku")
	return cfg
}

func loadTest() Config {
	cfg := loadShared(ModeTest)
	cfg.AppPort = portFromURL(GetEnv("TEST_API_URL", ""))
	cfg.DBURL = GetEnv("TEST_DB_URL", "")
	cfg.RedisAddr = GetEnv("TEST_REDIS_ADDR", "")
	cfg.RedisDB = GetEnvInt("TEST_REDIS_DB", TestRedisDB)
	cfg.MongoURI = GetEnv("TEST_MONGO_URI", "")
	cfg.MongoDB = GetEnv("TEST_MONGO_DB", "")
	return cfg
}

type field struct {
	name  string
	value string
}

func (c Config) ValidateAPI() error {
	required := []field{
		{"DB_URL", c.DBURL},
		{"JWT_SECRET", c.JWTSecret},
		{"JWT_REFRESH_SECRET", c.JWTRefreshSecret},
		{"REDIS_ADDR", c.RedisAddr},
		{"MONGO_URI", c.MongoURI},
		{"MONGO_DB", c.MongoDB},
	}

	if c.Mode == ModeTest {
		required = append(required,
			field{"TEST_ADMIN_NAME", c.AdminName},
			field{"TEST_ADMIN_EMAIL", c.AdminEmail},
			field{"TEST_ADMIN_PASSWORD", c.AdminPassword},
		)
	}
	err := c.requireFields(required...)
	if err != nil {
		return err
	}
	if c.AppPort < 1 || c.AppPort > 65535 {
		if c.Mode == ModeTest {
			return fmt.Errorf("%w: TEST_API_URL harus memuat port, misalnya http://localhost:8081", ErrNotConfigured)
		}
		return fmt.Errorf("APP_PORT tidak valid: %d", c.AppPort)
	}
	return nil
}

func (c Config) ValidateWorker() error {
	err := c.requireFields(
		field{"REDIS_ADDR", c.RedisAddr},
		field{"MONGO_URI", c.MongoURI},
		field{"MONGO_DB", c.MongoDB},
	)
	if err != nil {
		return err
	}
	if c.WorkerConcurrency < 1 {
		return fmt.Errorf("WORKER_CONCURRENCY harus lebih besar dari 0, dapat %d", c.WorkerConcurrency)
	}
	return nil
}

func (c Config) requireFields(fields ...field) error {
	var missing []string
	for _, f := range fields {
		if strings.TrimSpace(f.value) == "" {
			missing = append(missing, c.variableName(f.name))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s", ErrNotConfigured, strings.Join(missing, ", "))
	}
	return nil
}

var testOverridden = map[string]bool{
	"DB_URL":     true,
	"REDIS_ADDR": true,
	"MONGO_URI":  true,
	"MONGO_DB":   true,
}

func (c Config) variableName(name string) string {
	if c.Mode == ModeTest && testOverridden[name] {
		return "TEST_" + name
	}
	return name
}

func CheckTestTargets(postgresURL, redisDB, mongoDB string) error {
	if redisDB != "" {
		if n, err := strconv.Atoi(redisDB); err != nil || n != TestRedisDB {
			return fmt.Errorf("%w: TEST_REDIS_DB harus %d", ErrUnsafeTarget, TestRedisDB)
		}
	}
	if mongoDB != "" && !strings.HasSuffix(mongoDB, testDatabaseSuffix) {
		return fmt.Errorf("%w: TEST_MONGO_DB harus berakhiran %s", ErrUnsafeTarget, testDatabaseSuffix)
	}
	if postgresURL != "" {
		u, err := url.Parse(postgresURL)
		if err != nil || !strings.HasSuffix(strings.Trim(u.Path, "/"), testDatabaseSuffix) {
			return fmt.Errorf("%w: database di TEST_DB_URL harus berakhiran %s", ErrUnsafeTarget, testDatabaseSuffix)
		}
	}
	return nil
}

// portFromURL mengambil port eksplisit dari sebuah URL, atau 0 bila tidak ada.
func portFromURL(raw string) int {
	u, err := url.Parse(raw)
	if err != nil {
		return 0
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return 0
	}
	return port
}
