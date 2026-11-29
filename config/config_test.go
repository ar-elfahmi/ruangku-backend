package config

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// configEnvKeys adalah semua variabel yang dibaca Load. Test mengosongkannya
// agar hasilnya tidak bergantung pada terminal atau file .env milik developer.
var configEnvKeys = []string{
	"APP_ENV", "APP_PORT", "APP_TIMEZONE", "DB_URL",
	"JWT_SECRET", "JWT_TTL_MINUTES", "JWT_REFRESH_SECRET", "JWT_REFRESH_TTL_HOURS",
	"REDIS_ADDR", "REDIS_DB", "MONGO_URI", "MONGO_DB", "WORKER_CONCURRENCY",
	"TEST_API_URL", "TEST_DB_URL", "TEST_REDIS_ADDR", "TEST_REDIS_DB",
	"TEST_MONGO_URI", "TEST_MONGO_DB",
	"TEST_ADMIN_NAME", "TEST_ADMIN_EMAIL", "TEST_ADMIN_PASSWORD",
}

// isolateEnv mengosongkan semua variabel konfigurasi dan pindah ke folder
// kosong yang punya go.mod, sehingga LoadEnv tidak menemukan .env apa pun.
func isolateEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnvKeys {
		t.Setenv(key, "")
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	t.Chdir(root)
}

func setEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for key, value := range values {
		t.Setenv(key, value)
	}
}

// validTestEnv adalah konfigurasi mode test yang lengkap dan aman, ditambah
// nilai development yang harus diabaikan.
func validTestEnv() map[string]string {
	return map[string]string{
		"APP_ENV":             "test",
		"TEST_API_URL":        "http://localhost:8081",
		"TEST_DB_URL":         "postgres://u:p@localhost:5432/ruangku_test?sslmode=disable",
		"TEST_REDIS_ADDR":     "127.0.0.1:6379",
		"TEST_REDIS_DB":       "15",
		"TEST_MONGO_URI":      "mongodb://127.0.0.1:27017",
		"TEST_MONGO_DB":       "ruangku_test",
		"TEST_ADMIN_NAME":     "Admin Test",
		"TEST_ADMIN_EMAIL":    "admin-test@example.test",
		"TEST_ADMIN_PASSWORD": "test-password",

		// Nilai development yang tidak boleh terpakai di mode test.
		"APP_PORT": "9000",
		"DB_URL":   "postgres://u:p@localhost:5432/ruangku?sslmode=disable",
		"REDIS_DB": "3",
		"MONGO_DB": "ruangku",
	}
}

func TestLoadDevDefaults(t *testing.T) {
	isolateEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"Mode", cfg.Mode, ModeDev},
		{"AppPort", cfg.AppPort, 8080},
		{"AppTimezone", cfg.AppTimezone, "Asia/Jakarta"},
		{"JWTTTLMinutes", cfg.JWTTTLMinutes, 15},
		{"JWTRefreshTTLHours", cfg.JWTRefreshTTLHours, 168},
		{"RedisAddr", cfg.RedisAddr, "127.0.0.1:6379"},
		{"RedisDB", cfg.RedisDB, 0},
		{"MongoURI", cfg.MongoURI, "mongodb://127.0.0.1:27017"},
		{"MongoDB", cfg.MongoDB, "ruangku"},
		{"WorkerConcurrency", cfg.WorkerConcurrency, 5},
		{"DBURL", cfg.DBURL, ""},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestLoadDevReadsRealVariablesAndIgnoresTestOnes(t *testing.T) {
	isolateEnv(t)
	setEnv(t, map[string]string{
		"DB_URL":             "postgres://u:p@localhost:5432/ruangku?sslmode=disable",
		"APP_PORT":           "9000",
		"REDIS_ADDR":         "10.0.0.5:6380",
		"REDIS_DB":           "2",
		"MONGO_URI":          "mongodb://dev:27017",
		"MONGO_DB":           "ruangku",
		"WORKER_CONCURRENCY": "3",
		"TEST_DB_URL":        "postgres://u:p@localhost:5432/ruangku_test?sslmode=disable",
		"TEST_REDIS_DB":      "15",
		"TEST_ADMIN_EMAIL":   "admin-test@example.test",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.DBURL != "postgres://u:p@localhost:5432/ruangku?sslmode=disable" || cfg.RedisDB != 2 {
		t.Fatalf("mode dev harus memakai variabel biasa: %+v", cfg)
	}
	if cfg.AppPort != 9000 || cfg.WorkerConcurrency != 3 || cfg.AdminEmail != "admin-test@example.test" {
		t.Fatalf("variabel biasa tidak terbaca: %+v", cfg)
	}
}

func TestLoadTestModeUsesTestVariables(t *testing.T) {
	isolateEnv(t)
	setEnv(t, validTestEnv())

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"Mode", cfg.Mode, ModeTest},
		{"AppPort", cfg.AppPort, 8081},
		{"DBURL", cfg.DBURL, "postgres://u:p@localhost:5432/ruangku_test?sslmode=disable"},
		{"RedisAddr", cfg.RedisAddr, "127.0.0.1:6379"},
		{"RedisDB", cfg.RedisDB, 15},
		{"MongoURI", cfg.MongoURI, "mongodb://127.0.0.1:27017"},
		{"MongoDB", cfg.MongoDB, "ruangku_test"},
		{"AdminName", cfg.AdminName, "Admin Test"},
		{"AdminEmail", cfg.AdminEmail, "admin-test@example.test"},
		{"AdminPassword", cfg.AdminPassword, "test-password"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v (nilai development tidak boleh terpakai)", c.name, c.got, c.want)
		}
	}
}

func TestLoadTestModeRedisDBDefaultsToTestDatabase(t *testing.T) {
	isolateEnv(t)
	setEnv(t, validTestEnv())
	t.Setenv("TEST_REDIS_DB", "") // REDIS_DB=3 milik development tidak boleh bocor

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RedisDB != TestRedisDB {
		t.Fatalf("RedisDB = %d, want %d", cfg.RedisDB, TestRedisDB)
	}
}

func TestLoadTestModeHasNoFallbackToDevelopmentTargets(t *testing.T) {
	isolateEnv(t)
	setEnv(t, map[string]string{
		"APP_ENV":    "test",
		"DB_URL":     "postgres://u:p@localhost:5432/ruangku?sslmode=disable",
		"REDIS_ADDR": "127.0.0.1:6379",
		"MONGO_URI":  "mongodb://127.0.0.1:27017",
		"MONGO_DB":   "ruangku",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DBURL != "" || cfg.RedisAddr != "" || cfg.MongoURI != "" || cfg.MongoDB != "" {
		t.Fatalf("mode test tidak boleh jatuh ke variabel development: %+v", cfg)
	}
	if err := cfg.ValidateAPI(); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("ValidateAPI harus ErrNotConfigured, dapat %v", err)
	}
}

func TestLoadTestModeRefusesUnsafeTargets(t *testing.T) {
	tests := []struct {
		name, key, value string
	}{
		{"postgres bukan _test", "TEST_DB_URL", "postgres://u:p@localhost:5432/ruangku?sslmode=disable"},
		{"postgres tanpa nama", "TEST_DB_URL", "postgres://u:p@localhost:5432/"},
		{"mongo bukan _test", "TEST_MONGO_DB", "ruangku"},
		{"redis db 0", "TEST_REDIS_DB", "0"},
		{"redis db bukan angka", "TEST_REDIS_DB", "lima-belas"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolateEnv(t)
			setEnv(t, validTestEnv())
			t.Setenv(tt.key, tt.value)

			cfg, err := Load()

			if !errors.Is(err, ErrUnsafeTarget) {
				t.Fatalf("harus ErrUnsafeTarget, dapat %v", err)
			}
			if cfg != (Config{}) {
				t.Fatalf("Config harus kosong saat ditolak: %+v", cfg)
			}
		})
	}
}

func TestLoadRejectsUnknownMode(t *testing.T) {
	isolateEnv(t)
	t.Setenv("APP_ENV", "production")

	if _, err := Load(); !errors.Is(err, ErrInvalidMode) {
		t.Fatalf("harus ErrInvalidMode, dapat %v", err)
	}
}

func TestLoadModeIgnoresCaseAndSpaces(t *testing.T) {
	isolateEnv(t)
	setEnv(t, validTestEnv())
	t.Setenv("APP_ENV", "  TEST ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Mode != ModeTest {
		t.Fatalf("Mode = %q, want test", cfg.Mode)
	}
}

func fullAPIConfig(mode Mode, port int) Config {
	return Config{
		Mode:             mode,
		AppPort:          port,
		DBURL:            "db",
		JWTSecret:        "a",
		JWTRefreshSecret: "b",
		AdminName:        "n",
		AdminEmail:       "e",
		AdminPassword:    "p",
		RedisAddr:        "r",
		MongoURI:         "m",
		MongoDB:          "d",
	}
}

func TestValidateAPI(t *testing.T) {
	if err := fullAPIConfig(ModeDev, 8080).ValidateAPI(); err != nil {
		t.Fatalf("config lengkap harus lolos: %v", err)
	}
	if err := fullAPIConfig(ModeTest, 8081).ValidateAPI(); err != nil {
		t.Fatalf("config test lengkap harus lolos: %v", err)
	}

	t.Run("dev menyebut nama variabel biasa", func(t *testing.T) {
		err := Config{Mode: ModeDev, AppPort: 8080}.ValidateAPI()

		if !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("harus ErrNotConfigured, dapat %v", err)
		}
		for _, name := range []string{"DB_URL", "JWT_SECRET", "JWT_REFRESH_SECRET", "REDIS_ADDR", "MONGO_URI"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("pesan harus menyebut %s: %v", name, err)
			}
		}
		if strings.Contains(err.Error(), "TEST_") {
			t.Errorf("mode dev tidak boleh menyebut TEST_*: %v", err)
		}
	})

	t.Run("admin opsional di dev", func(t *testing.T) {
		cfg := fullAPIConfig(ModeDev, 8080)
		cfg.AdminName, cfg.AdminEmail, cfg.AdminPassword = "", "", ""

		if err := cfg.ValidateAPI(); err != nil {
			t.Fatalf("dev tanpa TEST_ADMIN_* harus lolos: %v", err)
		}
	})

	t.Run("admin wajib di test", func(t *testing.T) {
		cfg := fullAPIConfig(ModeTest, 8081)
		cfg.AdminEmail, cfg.AdminPassword = "", ""

		err := cfg.ValidateAPI()

		if !errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "TEST_ADMIN_EMAIL") {
			t.Fatalf("harus menyebut TEST_ADMIN_EMAIL, dapat %v", err)
		}
	})

	t.Run("test menyebut nama TEST_ kecuali JWT", func(t *testing.T) {
		err := Config{Mode: ModeTest, AppPort: 8081}.ValidateAPI()

		if !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("harus ErrNotConfigured, dapat %v", err)
		}
		for _, name := range []string{"TEST_DB_URL", "TEST_ADMIN_EMAIL", "TEST_REDIS_ADDR", "TEST_MONGO_DB", "JWT_SECRET"} {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("pesan harus menyebut %s: %v", name, err)
			}
		}
		if strings.Contains(err.Error(), "TEST_JWT_SECRET") {
			t.Errorf("JWT_SECRET tidak punya versi TEST_: %v", err)
		}
	})

	t.Run("test tanpa port di TEST_API_URL", func(t *testing.T) {
		err := fullAPIConfig(ModeTest, 0).ValidateAPI()

		if !errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "TEST_API_URL") {
			t.Fatalf("harus menyebut TEST_API_URL, dapat %v", err)
		}
	})

	t.Run("port dev tidak valid", func(t *testing.T) {
		err := fullAPIConfig(ModeDev, 70000).ValidateAPI()

		if err == nil || !strings.Contains(err.Error(), "APP_PORT") {
			t.Fatalf("harus menolak APP_PORT di luar rentang, dapat %v", err)
		}
	})
}

func TestValidateWorkerNeedsOnlyRedisAndMongo(t *testing.T) {
	cfg := Config{Mode: ModeDev, RedisAddr: "r", MongoURI: "m", MongoDB: "d", WorkerConcurrency: 2}
	if err := cfg.ValidateWorker(); err != nil {
		t.Fatalf("worker tidak butuh PostgreSQL, JWT, atau admin: %v", err)
	}

	cfg.WorkerConcurrency = 0
	if err := cfg.ValidateWorker(); err == nil || !strings.Contains(err.Error(), "WORKER_CONCURRENCY") {
		t.Fatalf("concurrency 0 harus ditolak, dapat %v", err)
	}

	err := Config{Mode: ModeTest, MongoURI: "m", MongoDB: "d", WorkerConcurrency: 1}.ValidateWorker()
	if !errors.Is(err, ErrNotConfigured) || !strings.Contains(err.Error(), "TEST_REDIS_ADDR") {
		t.Fatalf("harus menyebut TEST_REDIS_ADDR, dapat %v", err)
	}
}

func TestCheckTestTargets(t *testing.T) {
	const okPostgres = "postgres://u:p@h:5432/ruangku_test?sslmode=disable"
	tests := []struct {
		name                     string
		postgres, redisDB, mongo string
		wantUnsafe               bool
	}{
		{"semua aman", okPostgres, "15", "ruangku_test", false},
		{"nilai kosong dilewati", "", "", "", false},
		{"postgres tanpa nama", "postgres://u:p@h:5432/", "15", "ruangku_test", true},
		{"postgres url rusak", "://bukan-url", "15", "ruangku_test", true},
		{"postgres development", "postgres://u:p@h:5432/ruangku?sslmode=disable", "15", "ruangku_test", true},
		{"mongo development", okPostgres, "15", "ruangku", true},
		{"redis db 0", okPostgres, "0", "ruangku_test", true},
		{"redis db bukan angka", okPostgres, "x", "ruangku_test", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckTestTargets(tt.postgres, tt.redisDB, tt.mongo)

			if got := errors.Is(err, ErrUnsafeTarget); got != tt.wantUnsafe {
				t.Fatalf("ErrUnsafeTarget = %v, want %v (err: %v)", got, tt.wantUnsafe, err)
			}
		})
	}
}

func TestPortFromURL(t *testing.T) {
	tests := []struct {
		raw  string
		want int
	}{
		{"http://localhost:8081", 8081},
		{"http://localhost", 0},
		{"", 0},
		{"://x", 0},
		{"http://localhost:abc", 0},
	}
	for _, tt := range tests {
		if got := portFromURL(tt.raw); got != tt.want {
			t.Errorf("portFromURL(%q) = %d, want %d", tt.raw, got, tt.want)
		}
	}
}
