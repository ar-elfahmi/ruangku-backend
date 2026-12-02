package queue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"ruangku-backend/app/model"
)

var sampleEvent = model.BookingStatusEvent{
	BookingID:  12,
	OwnerID:    3,
	Status:     model.StatusPending,
	OccurredAt: time.Date(2030, 12, 1, 10, 0, 0, 0, time.FixedZone("WIB", 7*3600)),
}

type fakeClient struct {
	err    error
	tasks  []*asynq.Task
	opts   [][]asynq.Option
	closed bool
}

func (f *fakeClient) EnqueueContext(ctx context.Context, task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	f.tasks = append(f.tasks, task)
	f.opts = append(f.opts, opts)
	return nil, f.err
}

func (f *fakeClient) Close() error {
	f.closed = true
	return nil
}

func optionValues(opts []asynq.Option) map[asynq.OptionType]any {
	values := map[asynq.OptionType]any{}
	for _, opt := range opts {
		values[opt.Type()] = opt.Value()
	}
	return values
}

func TestProducerEnqueuesTask(t *testing.T) {
	client := &fakeClient{}
	p := newProducer(client, Config{Queue: "it-queue"})

	if err := p.EnqueueBookingStatus(context.Background(), sampleEvent); err != nil {
		t.Fatalf("enqueue gagal: %v", err)
	}
	if len(client.tasks) != 1 || client.tasks[0].Type() != TaskTypeBookingStatus {
		t.Fatalf("task tidak masuk: %+v", client.tasks)
	}
	if got := optionValues(client.opts[0])[asynq.TaskIDOpt]; got != "booking-12-pending" {
		t.Fatalf("task id salah: %v", got)
	}
}

// B-U1: pemetaan event ke task: tipe, payload, dan keempat opsi.
func TestProducerBuildsTaskWithPayloadAndOptions(t *testing.T) {
	client := &fakeClient{}
	p := newProducer(client, Config{Queue: "it-queue"})

	if err := p.EnqueueBookingStatus(context.Background(), sampleEvent); err != nil {
		t.Fatalf("enqueue gagal: %v", err)
	}
	if len(client.tasks) != 1 {
		t.Fatalf("harus tepat satu task, dapat %d", len(client.tasks))
	}
	task := client.tasks[0]

	if task.Type() != "notification:booking_status" {
		t.Fatalf("type task salah: %s", task.Type())
	}

	var payload model.BookingStatusEvent
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		t.Fatalf("payload bukan JSON event: %v", err)
	}
	if payload.BookingID != 12 || payload.OwnerID != 3 || payload.Status != model.StatusPending || !payload.OccurredAt.Equal(sampleEvent.OccurredAt) {
		t.Fatalf("payload salah: %+v", payload)
	}

	got := optionValues(client.opts[0])
	want := map[asynq.OptionType]any{
		asynq.TaskIDOpt:   "booking-12-pending",
		asynq.QueueOpt:    "it-queue",
		asynq.MaxRetryOpt: 5,
		asynq.TimeoutOpt:  30 * time.Second,
	}
	for optType, wantValue := range want {
		if got[optType] != wantValue {
			t.Errorf("opsi %v = %v, want %v", optType, got[optType], wantValue)
		}
	}
	if len(got) != len(want) {
		t.Errorf("opsi tak terduga: %v", got)
	}
}

// Task ID berbeda untuk setiap status booking yang sama, dan sama untuk
// pengiriman ulang status yang sama (dasar idempotensi di sisi Asynq).
func TestProducerTaskIDPerBookingAndStatus(t *testing.T) {
	tests := []struct {
		bookingID int
		status    string
		want      string
	}{
		{12, model.StatusPending, "booking-12-pending"},
		{12, model.StatusApproved, "booking-12-approved"},
		{12, model.StatusRejected, "booking-12-rejected"},
		{7, model.StatusCancelled, "booking-7-cancelled"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			client := &fakeClient{}
			p := newProducer(client, Config{})
			e := sampleEvent
			e.BookingID, e.Status = tt.bookingID, tt.status

			if err := p.EnqueueBookingStatus(context.Background(), e); err != nil {
				t.Fatalf("enqueue gagal: %v", err)
			}
			if got := optionValues(client.opts[0])[asynq.TaskIDOpt]; got != tt.want {
				t.Fatalf("task id = %v, want %s", got, tt.want)
			}
		})
	}
}

func TestProducerDefaultsQueue(t *testing.T) {
	client := &fakeClient{}
	p := newProducer(client, Config{})

	if err := p.EnqueueBookingStatus(context.Background(), sampleEvent); err != nil {
		t.Fatalf("enqueue gagal: %v", err)
	}
	if got := optionValues(client.opts[0])[asynq.QueueOpt]; got != DefaultQueue {
		t.Fatalf("queue kosong harus memakai %s, dapat %v", DefaultQueue, got)
	}
}

// Producer dan worker memakai aturan nama antrean yang sama, sehingga
// Config kosong di kedua sisi tetap bertemu di antrean notifikasi.
func TestQueueNameSharedByProducerAndWorker(t *testing.T) {
	if got := (Config{}).queueName(); got != DefaultQueue {
		t.Fatalf("queue kosong = %q, want %q", got, DefaultQueue)
	}
	if got := (Config{Queue: "it-queue"}).queueName(); got != "it-queue" {
		t.Fatalf("queue eksplisit = %q, want it-queue", got)
	}

	client := &fakeClient{}
	if err := newProducer(client, Config{}).EnqueueBookingStatus(context.Background(), sampleEvent); err != nil {
		t.Fatalf("enqueue gagal: %v", err)
	}
	if got := optionValues(client.opts[0])[asynq.QueueOpt]; got != (Config{}).queueName() {
		t.Fatalf("producer memakai queue %v, worker memakai %q", got, (Config{}).queueName())
	}
}

func TestProducerTreatsTaskIDConflictAsSuccess(t *testing.T) {
	client := &fakeClient{err: asynq.ErrTaskIDConflict}
	p := newProducer(client, Config{})

	if err := p.EnqueueBookingStatus(context.Background(), sampleEvent); err != nil {
		t.Fatalf("ErrTaskIDConflict harus dianggap sukses, dapat %v", err)
	}
}

func TestProducerReturnsOtherErrors(t *testing.T) {
	redisDown := errors.New("dial tcp 127.0.0.1:6379: connection refused")
	client := &fakeClient{err: redisDown}
	p := newProducer(client, Config{})

	err := p.EnqueueBookingStatus(context.Background(), sampleEvent)
	if !errors.Is(err, redisDown) {
		t.Fatalf("error Redis harus diteruskan, dapat %v", err)
	}
}

func TestProducerRejectsInvalidEventWithoutEnqueue(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*model.BookingStatusEvent)
	}{
		{"status tidak dikenal", func(e *model.BookingStatusEvent) { e.Status = "created" }},
		{"status kosong", func(e *model.BookingStatusEvent) { e.Status = "" }},
		{"status beda huruf besar", func(e *model.BookingStatusEvent) { e.Status = "APPROVED" }},
		{"booking id nol", func(e *model.BookingStatusEvent) { e.BookingID = 0 }},
		{"booking id negatif", func(e *model.BookingStatusEvent) { e.BookingID = -1 }},
		{"owner id nol", func(e *model.BookingStatusEvent) { e.OwnerID = 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &fakeClient{}
			p := newProducer(client, Config{})
			bad := sampleEvent
			tt.mutate(&bad)

			if err := p.EnqueueBookingStatus(context.Background(), bad); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("harus ErrInvalidEvent, dapat %v", err)
			}
			if len(client.tasks) != 0 {
				t.Fatal("event tidak valid tidak boleh masuk antrean")
			}
		})
	}
}

func TestProducerCloseClosesClient(t *testing.T) {
	client := &fakeClient{}
	p := newProducer(client, Config{})

	if err := p.Close(); err != nil || !client.closed {
		t.Fatalf("Close harus menutup client: err=%v", err)
	}
}

func TestProducerSatisfiesEnqueuer(t *testing.T) {
	var _ interface {
		EnqueueBookingStatus(context.Context, model.BookingStatusEvent) error
	} = NewProducer(Config{})
}
