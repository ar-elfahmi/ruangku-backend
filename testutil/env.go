// Package testutil berisi bantuan untuk integration test (build tag
// integration). Paket ini tidak dipakai oleh kode produksi.
package testutil

import (
	"errors"
	"testing"

	"ruangku-backend/config"
)

var (
	ErrNotConfigured = errors.New("variabel TEST_* belum diset")
	ErrUnsafeTarget  = errors.New("target test tidak aman")
)

func Require(t testing.TB) config.Env {
	t.Helper()
	env, err := config.LoadEnv()
	switch {
	case errors.Is(err, ErrNotConfigured):
		t.Skip(err.Error())
	case err != nil:
		t.Fatalf("integration test ditolak: %v", err)
	}
	return env
}
