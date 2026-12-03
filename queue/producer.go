package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"

	"ruangku-backend/app/model"
	"ruangku-backend/app/service"
)

const (
	TaskTypeBookingStatus = "notification:booking_status"
	maxRetry              = 5
	taskTimeout           = 30 * time.Second
)

var ErrInvalidEvent = errors.New("event status booking tidak valid")

type Producer interface {
	service.NotificationEnqueuer
	Close() error
}

// taskClient adalah bagian *asynq.Client yang dipakai producer, dipisah agar producer bisa dites tanpa Redis.
type taskClient interface {
	EnqueueContext(ctx context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
	Close() error
}

type producer struct {
	client taskClient
	cfg    Config
}

func NewProducer(cfg Config) Producer {
	return &producer{client: asynq.NewClient(asynq.RedisClientOpt{Addr: cfg.RedisAddr, DB: cfg.RedisDB}), cfg: cfg}
}

func newProducer(client taskClient, cfg Config) *producer {
	return &producer{client: client, cfg: cfg}
}

// EnqueueBookingStatus memasukkan task ke antrean.
func (p *producer) EnqueueBookingStatus(ctx context.Context, e model.BookingStatusEvent) error {

	if e.Status != model.StatusPending && e.Status != model.StatusApproved && e.Status != model.StatusRejected && e.Status != model.StatusCancelled {
		return ErrInvalidEvent
	}

	if e.BookingID < 1 || e.OwnerID < 1 {
		return ErrInvalidEvent
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode event booking %d: %w", e.BookingID, err)
	}

	opts := []asynq.Option{
		asynq.TaskID(fmt.Sprintf("booking-%d-%s", e.BookingID, e.Status)),
		asynq.Queue(p.cfg.queueName()),
		asynq.MaxRetry(maxRetry),
		asynq.Timeout(taskTimeout),
	}

	task := asynq.NewTask(TaskTypeBookingStatus, payload)

	if _, err := p.client.EnqueueContext(ctx, task, opts...); err != nil {
		if errors.Is(err, asynq.ErrTaskIDConflict) {
			return nil
		}
		return fmt.Errorf("enqueue notifikasi booking %d (%s): %w", e.BookingID, e.Status, err)
	}
	return nil
}

func (p *producer) Close() error {
	return p.client.Close()
}

var _ Producer = (*producer)(nil)
