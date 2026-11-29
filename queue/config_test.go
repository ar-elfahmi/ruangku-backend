package queue

import (
	"testing"

	"ruangku-backend/config"
)

func TestFromConfigMapsRedisAndWorkerSettings(t *testing.T) {
	cfg := FromConfig(config.Config{RedisAddr: "10.0.0.5:6380", RedisDB: 15, WorkerConcurrency: 2})

	if cfg.RedisAddr != "10.0.0.5:6380" || cfg.RedisDB != 15 || cfg.Concurrency != 2 {
		t.Fatalf("nilai Redis/worker tidak terbawa: %+v", cfg)
	}
	if cfg.Queue != DefaultQueue {
		t.Fatalf("Queue = %q, want %q", cfg.Queue, DefaultQueue)
	}
	if cfg.RetryDelay != nil {
		t.Fatal("RetryDelay harus nil (backoff bawaan Asynq)")
	}
}

func TestRedisOptUsesAddressAndDatabase(t *testing.T) {
	opt := Config{RedisAddr: "127.0.0.1:6379", RedisDB: 15}.RedisOpt()

	if opt.Addr != "127.0.0.1:6379" || opt.DB != 15 {
		t.Fatalf("opsi Redis salah: %+v", opt)
	}
}
