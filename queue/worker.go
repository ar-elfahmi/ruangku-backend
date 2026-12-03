package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"ruangku-backend/app/model"
	"ruangku-backend/app/repository"
	"sync"

	"github.com/hibiken/asynq"
)

const DefaultQueue = "notifications"

var ErrWorkerStopped = errors.New("worker sudah dihentikan")

type Worker struct {
	server *asynq.Server
	mux    *asynq.ServeMux

	stop chan struct{}
	once sync.Once
}

type Config struct {
	RedisAddr   string
	RedisDB     int
	Queue       string
	Concurrency int
	RetryDelay  asynq.RetryDelayFunc
}

func (c Config) queueName() string {
	if c.Queue == "" {
		return DefaultQueue
	}
	return c.Queue
}

type NotificationStore interface {
	InsertNotification(ctx context.Context, n model.Notification) error
}

type processor struct {
	store NotificationStore
}

// ProcessBookingStatus membuat notifikasi dari task lalu menyimpannya.
//
//   - Berhasil, atau notifikasi itu sudah ada (ErrDuplicate): nil.
//   - Payload rusak atau status tidak dikenal: SkipRetry. Mengulang tidak
//     akan memperbaikinya, jadi task langsung diarsipkan.
//   - Kegagalan lain (misalnya MongoDB mati): error biasa, Asynq mengulang
//     dengan backoff sampai batas retry lalu mengarsipkannya.
func (p *processor) ProcessBookingStatus(ctx context.Context, task *asynq.Task) error {
	var e model.BookingStatusEvent
	if err := json.Unmarshal(task.Payload(), &e); err != nil {
		return fmt.Errorf("payload task rusak: %w: %w", err, asynq.SkipRetry)
	}

	title, message, err := "", "", ErrInvalidEvent

	switch e.Status {
	case model.StatusPending:
		title, message, err = "Peminjaman diajukan", fmt.Sprintf("Peminjaman #%d berhasil diajukan dan menunggu persetujuan.", e.BookingID), nil
	case model.StatusApproved:
		title, message, err = "Peminjaman disetujui", fmt.Sprintf("Peminjaman #%d telah disetujui.", e.BookingID), nil
	case model.StatusRejected:
		title, message, err = "Peminjaman ditolak", fmt.Sprintf("Peminjaman #%d ditolak oleh pengelola.", e.BookingID), nil
	case model.StatusCancelled:
		title, message, err = "Peminjaman dibatalkan", fmt.Sprintf("Peminjaman #%d telah dibatalkan.", e.BookingID), nil
	}

	if err != nil || e.BookingID < 1 || e.OwnerID < 1 {
		return fmt.Errorf("event booking %d (%s) tidak valid: %w: %w", e.BookingID, e.Status, ErrInvalidEvent, asynq.SkipRetry)
	}

	err = p.store.InsertNotification(ctx, model.Notification{
		UserID:    e.OwnerID,
		BookingID: e.BookingID,
		Status:    e.Status,
		Title:     title,
		Message:   message,
		CreatedAt: e.OccurredAt,
	})
	if err != nil && !errors.Is(err, repository.ErrDuplicate) {
		return fmt.Errorf("simpan notifikasi booking %d (%s): %w", e.BookingID, e.Status, err)
	}
	return nil
}

func NewWorker(cfg Config, store NotificationStore) *Worker {
	p := &processor{store: store}
	mux := asynq.NewServeMux()
	mux.HandleFunc(TaskTypeBookingStatus, p.ProcessBookingStatus)

	asyncqConfig := asynq.Config{
		Concurrency:    cfg.Concurrency,
		Queues:         map[string]int{cfg.queueName(): 1},
		RetryDelayFunc: cfg.RetryDelay,
		ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
			log.Printf("worker: task %s gagal: %v", task.Type(), err)
		}),
	}

	return &Worker{
		server: asynq.NewServer(asynq.RedisClientOpt{Addr: cfg.RedisAddr, DB: cfg.RedisDB}, asyncqConfig),
		mux:    mux,
		stop:   make(chan struct{}),
	}
}

func (w *Worker) Run() error {
	select {
	case <-w.stop:
		return ErrWorkerStopped
	default:
	}
	if err := w.server.Start(w.mux); err != nil {
		return err
	}
	<-w.stop
	return nil
}

func (w *Worker) Shutdown() {
	w.once.Do(func() {
		close(w.stop)
		w.server.Shutdown()
	})
}
