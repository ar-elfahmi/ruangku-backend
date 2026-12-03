package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"ruangku-backend/app/model"
	"ruangku-backend/app/repository"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

type fakeStore struct {
	err      error
	inserted []model.Notification
}

func TestNewWorkerDoesNotConnectToRedis(t *testing.T) {
	// Alamat yang pasti mati: membuat worker tidak boleh membuka koneksi.
	w := NewWorker(Config{RedisAddr: "127.0.0.1:1", Queue: "it-queue", Concurrency: 2}, &fakeStore{})
	if w == nil {
		t.Fatal("NewWorker mengembalikan nil")
	}
	w.Shutdown()
}

func TestWorkerRunAfterShutdownFails(t *testing.T) {
	w := NewWorker(Config{RedisAddr: "127.0.0.1:1", Concurrency: 1}, &fakeStore{})
	w.Shutdown()

	done := make(chan error, 1)
	go func() { done <- w.Run() }()

	select {
	case err := <-done:
		if !errors.Is(err, ErrWorkerStopped) {
			t.Fatalf("Run setelah Shutdown harus ErrWorkerStopped, dapat %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run setelah Shutdown tidak boleh menggantung")
	}
}

func TestWorkerShutdownIsIdempotent(t *testing.T) {
	w := NewWorker(Config{RedisAddr: "127.0.0.1:1", Concurrency: 1}, &fakeStore{})
	w.Shutdown()
	w.Shutdown() // tidak boleh panic (close dua kali)
}

func (f *fakeStore) InsertNotification(ctx context.Context, n model.Notification) error {
	f.inserted = append(f.inserted, n)
	return f.err
}

func taskFor(t *testing.T, e model.BookingStatusEvent) *asynq.Task {
	t.Helper()
	payload, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return asynq.NewTask(TaskTypeBookingStatus, payload)
}

func TestProcessBookingStatusStoresNotification(t *testing.T) {
	store := &fakeStore{}
	p := &processor{store: store}

	if err := p.ProcessBookingStatus(context.Background(), taskFor(t, sampleEvent)); err != nil {
		t.Fatalf("ProcessBookingStatus: %v", err)
	}

	if len(store.inserted) != 1 {
		t.Fatalf("harus menyimpan tepat satu notifikasi, dapat %d", len(store.inserted))
	}
	n := store.inserted[0]
	if n.UserID != 3 || n.BookingID != 12 || n.Status != model.StatusPending {
		t.Fatalf("pemilik/booking/status salah: %+v", n)
	}
	if n.Title != "Peminjaman diajukan" || n.Message != "Peminjaman #12 berhasil diajukan dan menunggu persetujuan." {
		t.Fatalf("teks salah: %q / %q", n.Title, n.Message)
	}
	if n.IsRead || n.ReadAt != nil || n.ID != "" {
		t.Fatalf("notifikasi baru harus belum dibaca dan tanpa id: %+v", n)
	}
	if !n.CreatedAt.Equal(sampleEvent.OccurredAt) {
		t.Fatalf("CreatedAt harus dari OccurredAt: %v", n.CreatedAt)
	}
}

// B-U4: judul dan isi notifikasi untuk keempat status.
func TestProcessBookingStatusTextPerStatus(t *testing.T) {
	tests := []struct {
		status      string
		wantTitle   string
		wantMessage string
	}{
		{model.StatusPending, "Peminjaman diajukan", "Peminjaman #12 berhasil diajukan dan menunggu persetujuan."},
		{model.StatusApproved, "Peminjaman disetujui", "Peminjaman #12 telah disetujui."},
		{model.StatusRejected, "Peminjaman ditolak", "Peminjaman #12 ditolak oleh pengelola."},
		{model.StatusCancelled, "Peminjaman dibatalkan", "Peminjaman #12 telah dibatalkan."},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			store := &fakeStore{}
			p := &processor{store: store}
			e := sampleEvent
			e.Status = tt.status

			if err := p.ProcessBookingStatus(context.Background(), taskFor(t, e)); err != nil {
				t.Fatalf("ProcessBookingStatus: %v", err)
			}

			if len(store.inserted) != 1 {
				t.Fatalf("harus menyimpan satu notifikasi, dapat %d", len(store.inserted))
			}
			n := store.inserted[0]
			if n.Status != tt.status || n.Title != tt.wantTitle || n.Message != tt.wantMessage {
				t.Fatalf("notifikasi salah: %+v", n)
			}
		})
	}
}

func TestProcessBookingStatusUnknownStatusIsInvalidEvent(t *testing.T) {
	for _, status := range []string{"", "created", "APPROVED"} {
		t.Run("status "+status, func(t *testing.T) {
			store := &fakeStore{}
			p := &processor{store: store}
			e := sampleEvent
			e.Status = status

			err := p.ProcessBookingStatus(context.Background(), taskFor(t, e))

			if !errors.Is(err, ErrInvalidEvent) || !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("harus ErrInvalidEvent dan SkipRetry, dapat %v", err)
			}
			if len(store.inserted) != 0 {
				t.Fatal("status tidak dikenal tidak boleh menyimpan apa pun")
			}
		})
	}
}

func TestProcessBookingStatusDuplicateIsSuccess(t *testing.T) {
	for name, err := range map[string]error{
		"langsung":  repository.ErrDuplicate,
		"dibungkus": fmt.Errorf("insert: %w", repository.ErrDuplicate),
	} {
		t.Run(name, func(t *testing.T) {
			p := &processor{store: &fakeStore{err: err}}
			if got := p.ProcessBookingStatus(context.Background(), taskFor(t, sampleEvent)); got != nil {
				t.Fatalf("ErrDuplicate harus dianggap sukses, dapat %v", got)
			}
		})
	}
}

func TestProcessBookingStatusPermanentFailuresSkipRetry(t *testing.T) {
	badStatus := sampleEvent
	badStatus.Status = "created"
	zeroOwner := sampleEvent
	zeroOwner.OwnerID = 0

	tests := []struct {
		name string
		task *asynq.Task
	}{
		{"payload bukan JSON", asynq.NewTask(TaskTypeBookingStatus, []byte("{bukan json"))},
		{"payload kosong", asynq.NewTask(TaskTypeBookingStatus, nil)},
		{"status tidak dikenal", taskFor(t, badStatus)},
		{"owner id nol", taskFor(t, zeroOwner)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			p := &processor{store: store}

			err := p.ProcessBookingStatus(context.Background(), tt.task)

			if !errors.Is(err, asynq.SkipRetry) {
				t.Fatalf("harus SkipRetry agar tidak diulang, dapat %v", err)
			}
			if len(store.inserted) != 0 {
				t.Fatal("task rusak tidak boleh menyimpan apa pun")
			}
		})
	}
}

func TestProcessBookingStatusStoreFailureIsRetried(t *testing.T) {
	mongoDown := errors.New("server selection timeout")
	p := &processor{store: &fakeStore{err: mongoDown}}

	err := p.ProcessBookingStatus(context.Background(), taskFor(t, sampleEvent))

	if !errors.Is(err, mongoDown) {
		t.Fatalf("error store harus diteruskan agar Asynq mengulang, dapat %v", err)
	}
	if errors.Is(err, asynq.SkipRetry) {
		t.Fatal("kegagalan sementara tidak boleh SkipRetry")
	}
}

func TestRepositorySatisfiesNotificationStore(t *testing.T) {
	var _ NotificationStore = repository.NotificationRepository(nil)
}
