package queue

import (
	"github.com/hibiken/asynq"

	"ruangku-backend/config"
)

const (
	// DefaultQueue adalah nama antrean untuk task notifikasi.
	DefaultQueue = "notifications"
)

// Config dipakai bersama oleh producer (API) dan worker. Test memakai Queue
// yang unik supaya tidak bentrok dengan worker lain di Redis yang sama.
type Config struct {
	RedisAddr   string
	RedisDB     int
	Queue       string
	Concurrency int // hanya dibaca worker

	// RetryDelay mengganti jeda antar-retry worker. Nil memakai backoff
	// eksponensial bawaan Asynq (jeda pertama puluhan detik); hanya test yang
	// perlu menggantinya.
	RetryDelay asynq.RetryDelayFunc
}

// FromConfig membuat Config queue dari konfigurasi aplikasi. Membaca
// environment hanya dilakukan oleh config.Load, jadi API, worker, dan test
// memakai nilai Redis yang sama persis dengan mode yang sedang aktif.
func FromConfig(cfg config.Config) Config {
	return Config{
		RedisAddr:   cfg.RedisAddr,
		RedisDB:     cfg.RedisDB,
		Queue:       DefaultQueue,
		Concurrency: cfg.WorkerConcurrency,
	}
}

// RedisOpt mengubah Config menjadi opsi koneksi Asynq.
func (c Config) RedisOpt() asynq.RedisClientOpt {
	return asynq.RedisClientOpt{Addr: c.RedisAddr, DB: c.RedisDB}
}
