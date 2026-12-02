package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"ruangku-backend/app/repository"
	"ruangku-backend/config"
	"ruangku-backend/database"
	"ruangku-backend/queue"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateWorker(); err != nil {
		return err
	}
	log.Printf("konfigurasi: mode=%s redis_db=%d mongo_db=%s", cfg.Mode, cfg.RedisDB, cfg.MongoDB)

	loc, err := time.LoadLocation(cfg.AppTimezone)
	if err != nil {
		return err
	}
	time.Local = loc

	mongoDB, err := database.NewMongo(context.Background(), cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		return err
	}

	store, err := repository.NewNotificationRepository(mongoDB)
	if err != nil {
		return err
	}

	workerConfig := queue.Config{
		RedisAddr:   cfg.RedisAddr,
		RedisDB:     cfg.RedisDB,
		Queue:       queue.DefaultQueue,
		Concurrency: cfg.WorkerConcurrency,
	}

	worker := queue.NewWorker(workerConfig, store)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		log.Println("menghentikan worker...")
		worker.Shutdown()
	}()

	log.Println("worker notifikasi berjalan")
	return worker.Run()
}
