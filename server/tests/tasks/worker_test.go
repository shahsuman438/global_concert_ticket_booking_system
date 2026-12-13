package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	. "concert-booking/server/internal/tasks"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// outcome is what the worker recorded for a task.
type outcome struct {
	result    string
	delay     time.Duration
	lastError string
}

// fakeRepository hands out the given claims once and records the results.
type fakeRepository struct {
	mu        sync.Mutex
	claims    []Claim
	claimErrs int // claims that fail before one works
	outcomes  chan outcome
}

func newFake(claims ...Claim) *fakeRepository {
	return &fakeRepository{claims: claims, outcomes: make(chan outcome, len(claims)+1)}
}

func (f *fakeRepository) Claim(context.Context, []string, time.Duration) (Claim, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimErrs > 0 {
		f.claimErrs--
		return Claim{}, false, errors.New("database down")
	}
	if len(f.claims) == 0 {
		return Claim{}, false, nil
	}
	c := f.claims[0]
	f.claims = f.claims[1:]
	return c, true, nil
}

func (f *fakeRepository) Succeed(context.Context, Task) error {
	f.outcomes <- outcome{result: StatusSucceeded}
	return nil
}

func (f *fakeRepository) Retry(_ context.Context, _ Task, d time.Duration, msg string) error {
	f.outcomes <- outcome{StatusQueued, d, msg}
	return nil
}

func (f *fakeRepository) Fail(_ context.Context, _ Task, msg string) error {
	f.outcomes <- outcome{result: StatusFailed, lastError: msg}
	return nil
}

func (f *fakeRepository) Release(context.Context, Task) error {
	f.outcomes <- outcome{result: "released"}
	return nil
}

func claim(attempt int) Claim {
	return Claim{Task: Task{ID: "t1", Name: "job", Attempts: attempt, MaxAttempts: 3}, Data: json.RawMessage(`{}`)}
}

func options() Options {
	return Options{
		PollInterval: time.Millisecond,
		Timeout:      50 * time.Millisecond,
		Backoff:      Backoff{Base: 10 * time.Second, Cap: time.Minute, Rand: func() float64 { return 0 }},
	}
}

func startWorker(t *testing.T, repo Repository, h Handler) *Worker {
	t.Helper()
	w := NewWorker(repo, quiet, options())
	if err := w.Register("job", h); err != nil {
		t.Fatal(err)
	}
	w.Start(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = w.Stop(ctx) // some tests have already stopped it
	})
	return w
}

func receive(t *testing.T, repo *fakeRepository) outcome {
	t.Helper()
	select {
	case o := <-repo.outcomes:
		return o
	case <-time.After(2 * time.Second):
		t.Fatal("no result recorded")
		return outcome{}
	}
}

func TestWorkerRecordsResults(t *testing.T) {
	failing := func(context.Context, Task, json.RawMessage) error { return errors.New("send failed") }
	cases := []struct {
		name    string
		attempt int
		handler Handler
		want    outcome
	}{
		{"success", 1, func(context.Context, Task, json.RawMessage) error { return nil }, outcome{result: StatusSucceeded}},
		{"retry", 1, failing, outcome{StatusQueued, 5 * time.Second, "send failed"}},
		{"second retry backs off further", 2, failing, outcome{StatusQueued, 10 * time.Second, "send failed"}},
		{"last attempt", 3, failing, outcome{result: StatusFailed, lastError: "send failed"}},
		{"permanent", 1, func(context.Context, Task, json.RawMessage) error {
			return Permanent(errors.New("no booking"))
		}, outcome{result: StatusFailed, lastError: "no booking"}},
		{"panic", 1, func(context.Context, Task, json.RawMessage) error {
			panic("fan@example.com")
		}, outcome{StatusQueued, 5 * time.Second, "handler panicked"}},
		{"timeout", 1, func(ctx context.Context, _ Task, _ json.RawMessage) error {
			<-ctx.Done()
			return ctx.Err()
		}, outcome{StatusQueued, 5 * time.Second, context.DeadlineExceeded.Error()}},
		{"lease expired on the last attempt", 4, func(context.Context, Task, json.RawMessage) error {
			t.Error("handler ran")
			return nil
		}, outcome{result: StatusFailed, lastError: "lease expired on the last attempt"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFake(claim(tc.attempt))
			startWorker(t, repo, tc.handler)
			if got := receive(t, repo); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWorkerKeepsPollingAfterDatabaseErrors(t *testing.T) {
	repo := newFake(claim(1))
	repo.claimErrs = 3
	startWorker(t, repo, func(context.Context, Task, json.RawMessage) error { return nil })
	if got := receive(t, repo); got.result != StatusSucceeded {
		t.Fatalf("got %+v", got)
	}
}

func TestStopLetsTheRunningTaskFinish(t *testing.T) {
	repo := newFake(claim(1))
	started, finish := make(chan struct{}), make(chan struct{})
	w := startWorker(t, repo, func(context.Context, Task, json.RawMessage) error {
		close(started)
		<-finish
		return nil
	})
	<-started
	stopped := make(chan error)
	go func() { stopped <- w.Stop(context.Background()) }()
	close(finish)
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if got := receive(t, repo); got.result != StatusSucceeded {
		t.Fatalf("got %+v", got)
	}
}

func TestStopReleasesATaskItCutsOff(t *testing.T) {
	// The last attempt, so releasing must not count as failing.
	repo := newFake(claim(3))
	started := make(chan struct{})
	w := startWorker(t, repo, func(ctx context.Context, _ Task, _ json.RawMessage) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if got := receive(t, repo); got.result != "released" {
		t.Fatalf("got %+v", got)
	}
}

func TestRegisterRejectsADuplicateName(t *testing.T) {
	w := NewWorker(newFake(), quiet, Options{})
	h := func(context.Context, Task, json.RawMessage) error { return nil }
	if err := w.Register("job", h); err != nil {
		t.Fatal(err)
	}
	if err := w.Register("job", h); err == nil {
		t.Fatal("registered twice")
	}
}

func TestBackoffDelay(t *testing.T) {
	least := DefaultBackoff
	least.Rand = func() float64 { return 0 }
	most := DefaultBackoff
	most.Rand = func() float64 { return 0.999999999 }

	for _, tc := range []struct {
		attempt int
		ceiling time.Duration
	}{{1, 133 * time.Second}, {2, 266 * time.Second}, {4, 15 * time.Minute}, {1000, 15 * time.Minute}} {
		low, high := least.Delay(tc.attempt), most.Delay(tc.attempt)
		if low != tc.ceiling/2 || high <= low || high > tc.ceiling {
			t.Errorf("attempt %d: got %v to %v, want %v to %v", tc.attempt, low, high, tc.ceiling/2, tc.ceiling)
		}
	}
}
