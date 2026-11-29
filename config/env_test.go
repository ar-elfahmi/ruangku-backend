package config

import (
	"os"
	"path/filepath"
	"testing"
)

// useEnvKey menyiapkan key unik yang pasti belum diset, dan memastikan
// environment dikembalikan seperti semula saat test selesai (godotenv
// memakai os.Setenv, yang tidak otomatis dibersihkan).
func useEnvKey(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadEnvFindsFileInWorkingDirectory(t *testing.T) {
	const key = "RUANGKU_TEST_CWD"
	useEnvKey(t, key)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	writeFile(t, filepath.Join(root, ".env"), key+"=dari-cwd\n")
	t.Chdir(root)

	LoadEnv()

	if got := os.Getenv(key); got != "dari-cwd" {
		t.Fatalf("%s = %q, want dari-cwd", key, got)
	}
}

func TestLoadEnvSearchesUpToModuleRoot(t *testing.T) {
	const key = "RUANGKU_TEST_PARENT"
	useEnvKey(t, key)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	writeFile(t, filepath.Join(root, ".env"), key+"=dari-root\n")
	deep := filepath.Join(root, "app", "service")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(deep) // seperti go test yang berjalan di folder paket

	LoadEnv()

	if got := os.Getenv(key); got != "dari-root" {
		t.Fatalf("%s = %q, want dari-root", key, got)
	}
}

func TestLoadEnvPrefersNearestFile(t *testing.T) {
	const key = "RUANGKU_TEST_NEAREST"
	useEnvKey(t, key)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	writeFile(t, filepath.Join(root, ".env"), key+"=root\n")
	sub := filepath.Join(root, "sub")
	writeFile(t, filepath.Join(sub, ".env"), key+"=sub\n")
	t.Chdir(sub)

	LoadEnv()

	if got := os.Getenv(key); got != "sub" {
		t.Fatalf("%s = %q, want sub (file terdekat menang)", key, got)
	}
}

func TestLoadEnvDoesNotLeaveModuleRoot(t *testing.T) {
	const key = "RUANGKU_TEST_ABOVE"
	useEnvKey(t, key)
	outer := t.TempDir()
	writeFile(t, filepath.Join(outer, ".env"), key+"=bocor\n") // di atas root modul
	root := filepath.Join(outer, "repo")
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)

	LoadEnv()

	if got := os.Getenv(key); got != "" {
		t.Fatalf("%s = %q: .env di atas root modul tidak boleh dimuat", key, got)
	}
}

func TestLoadEnvWithoutModuleOnlyUsesWorkingDirectory(t *testing.T) {
	const key = "RUANGKU_TEST_NOMOD"
	useEnvKey(t, key)
	outer := t.TempDir()
	writeFile(t, filepath.Join(outer, ".env"), key+"=di-atas\n")
	sub := filepath.Join(outer, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)

	LoadEnv()

	if got := os.Getenv(key); got != "" {
		t.Fatalf("%s = %q: tanpa go.mod hanya folder kerja yang dicari", key, got)
	}
}

func TestLoadEnvDoesNotOverrideExistingVariables(t *testing.T) {
	const key = "RUANGKU_TEST_KEEP"
	t.Setenv(key, "dari-terminal")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	writeFile(t, filepath.Join(root, ".env"), key+"=dari-file\n")
	t.Chdir(root)

	LoadEnv()

	if got := os.Getenv(key); got != "dari-terminal" {
		t.Fatalf("%s = %q, want dari-terminal (variabel terminal harus menang)", key, got)
	}
}

func TestLoadEnvWithoutFileIsNotAnError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module x\n")
	t.Chdir(root)

	LoadEnv() // tidak boleh panic
}
