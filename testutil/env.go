// Package testutil berisi bantuan untuk integration test (build tag
// integration). Paket ini tidak dipakai oleh kode produksi.
package testutil

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"ruangku-backend/config"
)

var (
	ErrNotConfigured = config.ErrNotConfigured
	ErrUnsafeTarget  = config.ErrUnsafeTarget
)

// Env adalah konfigurasi sisi test: ke mana test mengirim request, dan
// database mana yang ia periksa langsung. API dan worker membaca TEST_* yang
// sama lewat config.Load saat dijalankan dengan APP_ENV=test.
type Env struct {
	APIURL        string
	DBURL         string
	RedisAddr     string
	RedisDB       int
	MongoURI      string
	MongoDB       string
	AdminEmail    string
	AdminPassword string
}

// Require membaca TEST_* dari environment atau file .env (lihat
// FromEnvironment). Test di-skip bila belum dikonfigurasi dan dihentikan
// bila targetnya bukan database test.
func Require(t testing.TB) Env {
	t.Helper()
	env, err := FromEnvironment()
	switch {
	case errors.Is(err, ErrNotConfigured):
		t.Skip(err.Error())
	case err != nil:
		t.Fatalf("integration test ditolak: %v", err)
	}
	return env
}

// FromEnvironment memuat .env lewat config.LoadEnv (dicari naik sampai root
// modul, karena go test berjalan di folder paket), lalu membaca TEST_*.
// Variabel yang sudah diset di terminal tidak ditimpa oleh isi .env.
func FromEnvironment() (Env, error) {
	config.LoadEnv()
	return LoadEnv(os.Getenv)
}

// LoadEnv membaca dan memvalidasi TEST_*. get dikirim dari luar agar fungsi
// ini bisa dites tanpa mengubah environment proses. Pemeriksaan keamanan
// target dilakukan oleh config.CheckTestTargets, aturan yang sama dengan
// yang dipakai API dan worker di mode test.
func LoadEnv(get func(string) string) (Env, error) {
	values := map[string]string{}
	var missing []string
	for _, key := range []string{
		"TEST_API_URL", "TEST_DB_URL", "TEST_REDIS_ADDR", "TEST_REDIS_DB",
		"TEST_MONGO_URI", "TEST_MONGO_DB", "TEST_ADMIN_EMAIL", "TEST_ADMIN_PASSWORD",
	} {
		values[key] = strings.TrimSpace(get(key))
		if values[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return Env{}, fmt.Errorf("%w: %s", ErrNotConfigured, strings.Join(missing, ", "))
	}

	err := config.CheckTestTargets(values["TEST_DB_URL"], values["TEST_REDIS_DB"], values["TEST_MONGO_DB"])
	if err != nil {
		return Env{}, err
	}

	return Env{
		APIURL:        strings.TrimRight(values["TEST_API_URL"], "/"),
		DBURL:         values["TEST_DB_URL"],
		RedisAddr:     values["TEST_REDIS_ADDR"],
		RedisDB:       config.TestRedisDB, // pasti sama dengan TEST_REDIS_DB setelah lolos pemeriksaan
		MongoURI:      values["TEST_MONGO_URI"],
		MongoDB:       values["TEST_MONGO_DB"],
		AdminEmail:    values["TEST_ADMIN_EMAIL"],
		AdminPassword: values["TEST_ADMIN_PASSWORD"],
	}, nil
}
