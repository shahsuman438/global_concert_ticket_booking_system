package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/debug"
	"slices"
	"time"
)

// Options tunes a Worker. A zero field takes its default.
type Options struct {
	PollInterval time.Duration
	Timeout      time.Duration // of one handler run
	Lease        time.Duration // must exceed Timeout
	Backoff      Backoff       // DefaultBackoff
}

// Worker processes queued tasks one at a time, in its own goroutine.
type Worker struct {
	repo     Repository
	logger   *slog.Logger
	opts     Options
	handlers map[string]Handler

	stopClaiming context.CancelFunc
	// abort is the parent of every handler context. It outlives the context
	// given to Start, so that a shutdown lets the running task finish.
	abort     context.Context
	abortTask context.CancelFunc
	done      chan struct{}
}

// NewWorker returns a worker with no handlers.
func NewWorker(repo Repository, logger *slog.Logger, opts Options) *Worker {
	if opts.PollInterval <= 0 {
		opts.PollInterval = defaultPollInterval
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.Lease <= 0 {
		opts.Lease = defaultLease
	}
	if opts.Backoff.Base <= 0 {
		opts.Backoff = DefaultBackoff
	}
	abort, abortTask := context.WithCancel(context.Background())
	return &Worker{
		repo: repo, logger: logger, opts: opts, handlers: map[string]Handler{},
		abort: abort, abortTask: abortTask,
	}
}

// Register sets the handler of a task name. Call it before Start.
func (w *Worker) Register(name string, h Handler) error {
	if _, ok := w.handlers[name]; ok {
		return fmt.Errorf("task %q is already registered", name)
	}
	w.handlers[name] = h
	return nil
}

// Start runs startProcessingTask in its own goroutine and returns at once.
// Call it once, and Stop when done.
func (w *Worker) Start(ctx context.Context) {
	ctx, w.stopClaiming = context.WithCancel(ctx)
	w.done = make(chan struct{})
	go w.startProcessingTask(ctx)
}

// Stop claims no more tasks and waits for the running one. If ctx ends first,
// the task is cancelled and goes back to the queue.
func (w *Worker) Stop(ctx context.Context) error {
	if w.done == nil {
		return nil
	}
	w.stopClaiming()
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
	}
	w.abortTask()
	select {
	case <-w.done:
	case <-time.After(abortGrace):
		// A handler ignored its context. Its lease will expire.
	}
	return fmt.Errorf("stop task worker: %w", ctx.Err())
}

// startProcessingTask processes due tasks one at a time until ctx is cancelled.
func (w *Worker) startProcessingTask(ctx context.Context) {
	defer close(w.done)
	// Only registered tasks are claimed, so during a rolling deploy a new kind
	// of task is left for a new instance.
	names := slices.Collect(maps.Keys(w.handlers))
	errorWait := w.opts.PollInterval

	for ctx.Err() == nil {
		found, err := w.processNext(ctx, names)
		var wait time.Duration
		switch {
		case err != nil:
			w.logger.Error("task queue unavailable", "error", err)
			wait, errorWait = errorWait, min(errorWait*2, maxErrorWait)
		case !found:
			wait, errorWait = w.opts.PollInterval, w.opts.PollInterval
		default:
			// Work through a backlog without pausing.
			errorWait = w.opts.PollInterval
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// processNext claims and runs one task, and reports whether there was one.
func (w *Worker) processNext(ctx context.Context, names []string) (bool, error) {
	// Not cancelled by shutdown: a claim cut off midway could commit unseen and
	// leave the task leased to nobody.
	claimCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), dbTimeout)
	claim, found, err := w.repo.Claim(claimCtx, names, w.opts.Lease)
	cancel()
	if err != nil || !found {
		return false, err
	}
	task := claim.Task
	log := w.logger.With("taskId", task.ID, "task", task.Name, "attempt", task.Attempts)

	// The lease of the last attempt expired, so a worker died while running it.
	if task.Attempts > task.MaxAttempts {
		log.Error("task failed", "error", "no attempts left")
		return true, w.save(func(ctx context.Context) error {
			return w.repo.Fail(ctx, task, leaseExpiredError)
		})
	}

	runErr := w.run(claim, log)
	return true, w.save(func(ctx context.Context) error {
		switch {
		case runErr == nil:
			log.Info("task succeeded")
			return w.repo.Succeed(ctx, task)
		case IsPermanent(runErr) || (task.Attempts >= task.MaxAttempts && w.abort.Err() == nil):
			log.Error("task failed", "error", runErr)
			return w.repo.Fail(ctx, task, runErr.Error())
		case w.abort.Err() != nil:
			log.Warn("task interrupted by shutdown")
			return w.repo.Release(ctx, task)
		default:
			delay := w.opts.Backoff.Delay(task.Attempts)
			log.Warn("task will be retried", "error", runErr, "delay", delay.String())
			return w.repo.Retry(ctx, task, delay, runErr.Error())
		}
	})
}

// run calls the task's handler with a timeout and turns a panic into an error.
func (w *Worker) run(claim Claim, log *slog.Logger) (err error) {
	ctx, cancel := context.WithTimeout(w.abort, w.opts.Timeout)
	defer cancel()
	defer func() {
		if recover() != nil {
			// The panic value is left out: it could hold personal data.
			log.Error("task handler panicked", "stack", string(debug.Stack()))
			err = errors.New("handler panicked")
		}
	}()
	return w.handlers[claim.Task.Name](ctx, claim.Task, claim.Data)
}

// save records a result with its own context, so that a cancelled or timed-out
// handler does not stop it.
func (w *Worker) save(record func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	return record(ctx)
}
