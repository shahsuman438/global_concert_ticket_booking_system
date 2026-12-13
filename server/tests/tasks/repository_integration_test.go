package tasks_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/tests/testdb"

	. "concert-booking/server/internal/tasks"
)

func TestMain(m *testing.M) { testdb.Main(m, "tasks") }

// newQueue returns the database and a task name no other test uses, so that
// tests never claim each other's tasks.
func newQueue(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	pool := testdb.Pool(t)
	name := "test_" + t.Name()
	clean := func() {
		if _, err := pool.Exec(context.Background(),
			`DELETE FROM task_queue WHERE metadata->>'task' = $1`, name); err != nil {
			t.Errorf("delete tasks: %v", err)
		}
	}
	clean() // left by an interrupted run
	t.Cleanup(clean)
	return pool, name
}

func enqueue(t *testing.T, pool *pgxpool.Pool, name string, n int) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit
	if err := Enqueue(ctx, tx, name, map[string]int{"n": n}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func row(t *testing.T, pool *pgxpool.Pool, name string) (status string, attempts int, lastError string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `
		SELECT status, attempts, COALESCE(last_error, '') FROM task_queue
		WHERE metadata->>'task' = $1`, name).Scan(&status, &attempts, &lastError); err != nil {
		t.Fatal(err)
	}
	return status, attempts, lastError
}

func claimOne(t *testing.T, repo Repository, name string, lease time.Duration) (Claim, bool) {
	t.Helper()
	c, found, err := repo.Claim(context.Background(), []string{name}, lease)
	if err != nil {
		t.Fatal(err)
	}
	return c, found
}

func TestConcurrentClaimsTakeEachTaskOnce(t *testing.T) {
	pool, name := newQueue(t)
	const n = 20
	for i := range n {
		enqueue(t, pool, name, i)
	}

	repo := NewRepository(pool)
	var mu sync.Mutex
	claimed := map[string]int{}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				c, found, err := repo.Claim(context.Background(), []string{name}, time.Minute)
				if err != nil || !found {
					if err != nil {
						t.Error(err)
					}
					return
				}
				mu.Lock()
				claimed[c.Task.ID]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(claimed) != n {
		t.Fatalf("claimed %d tasks, want %d", len(claimed), n)
	}
	for id, times := range claimed {
		if times != 1 {
			t.Errorf("task %s claimed %d times", id, times)
		}
	}
}

func TestExpiredLeaseIsReclaimedAndTheStaleResultIgnored(t *testing.T) {
	pool, name := newQueue(t)
	enqueue(t, pool, name, 1)
	repo := NewRepository(pool)
	ctx := context.Background()

	stale, found := claimOne(t, repo, name, -time.Second) // already expired
	if !found || stale.Task.Attempts != 1 {
		t.Fatalf("got %+v, %v", stale, found)
	}
	current, found := claimOne(t, repo, name, time.Minute)
	if !found || current.Task.ID != stale.Task.ID || current.Task.Attempts != 2 {
		t.Fatalf("got %+v, %v", current, found)
	}
	if _, found := claimOne(t, repo, name, time.Minute); found {
		t.Fatal("claimed a leased task")
	}

	if err := repo.Succeed(ctx, stale.Task); err != nil {
		t.Fatal(err)
	}
	if status, _, _ := row(t, pool, name); status != StatusProcessing {
		t.Fatalf("stale result applied: %s", status)
	}

	if err := repo.Release(ctx, current.Task); err != nil {
		t.Fatal(err)
	}
	if status, attempts, _ := row(t, pool, name); status != StatusQueued || attempts != 1 {
		t.Fatalf("released as %s with %d attempts", status, attempts)
	}
}

func TestRetryWaitsForItsDelay(t *testing.T) {
	pool, name := newQueue(t)
	enqueue(t, pool, name, 1)
	repo := NewRepository(pool)

	c, _ := claimOne(t, repo, name, time.Minute)
	if err := repo.Retry(context.Background(), c.Task, time.Hour, "boom"); err != nil {
		t.Fatal(err)
	}
	if _, found := claimOne(t, repo, name, time.Minute); found {
		t.Fatal("claimed before run_at")
	}
	if status, attempts, lastError := row(t, pool, name); status != StatusQueued || attempts != 1 || lastError != "boom" {
		t.Fatalf("got %s, %d, %q", status, attempts, lastError)
	}
}

// runUntil starts a worker and waits until the named handler has succeeded n
// times or the deadline passes.
func runUntil(t *testing.T, pool *pgxpool.Pool, name string, n int, h Handler) {
	t.Helper()
	done := make(chan struct{}, n)
	w := NewWorker(NewRepository(pool), quiet, Options{
		PollInterval: time.Millisecond,
		Backoff:      Backoff{Base: time.Millisecond, Cap: time.Millisecond},
	})
	if err := w.Register(name, func(ctx context.Context, task Task, data json.RawMessage) error {
		err := h(ctx, task, data)
		if err == nil {
			done <- struct{}{}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.Start(context.Background())
	// Stop waits for the last result to be saved.
	defer func() {
		if err := w.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	for range n {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("tasks did not finish")
		}
	}
}

func TestWorkerRunsTasksOneAtATimeOldestFirst(t *testing.T) {
	pool, name := newQueue(t)
	for i := range 3 {
		enqueue(t, pool, name, i)
	}

	// Unsynchronised on purpose: overlapping runs would fail with -race too.
	var order []int
	running := 0
	runUntil(t, pool, name, 3, func(_ context.Context, _ Task, data json.RawMessage) error {
		running++
		defer func() { running-- }()
		if running != 1 {
			t.Errorf("%d tasks running", running)
		}
		var in struct{ N int }
		if err := json.Unmarshal(data, &in); err != nil {
			return err
		}
		order = append(order, in.N)
		time.Sleep(20 * time.Millisecond) // give an overlap the chance to happen
		return nil
	})

	if !slices.Equal(order, []int{0, 1, 2}) {
		t.Fatalf("ran in order %v", order)
	}
}

func TestWorkerRetriesUntilSuccess(t *testing.T) {
	pool, name := newQueue(t)
	enqueue(t, pool, name, 1)

	calls := 0
	runUntil(t, pool, name, 1, func(context.Context, Task, json.RawMessage) error {
		if calls++; calls < 3 {
			return errors.New("not yet")
		}
		return nil
	})

	if status, attempts, lastError := row(t, pool, name); status != StatusSucceeded || attempts != 3 || lastError != "" {
		t.Fatalf("got %s, %d, %q", status, attempts, lastError)
	}
}
