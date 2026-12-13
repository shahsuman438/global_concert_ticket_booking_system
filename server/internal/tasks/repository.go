package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Enqueue adds a task inside the caller's transaction, so that it exists if and
// only if the change that caused it commits. data must hold no personal data.
func Enqueue(ctx context.Context, tx pgx.Tx, name string, data any) error {
	metadata, err := json.Marshal(struct {
		Task string `json:"task"`
		Data any    `json:"data"`
	}{name, data})
	if err != nil {
		return fmt.Errorf("marshal task %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO task_queue (metadata) VALUES ($1)`, metadata); err != nil {
		return fmt.Errorf("enqueue task %s: %w", name, err)
	}
	return nil
}

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository keeps the queue in PostgreSQL. All times are the database's.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

// Claim is one statement, so its row lock is released as soon as it returns.
// SKIP LOCKED lets several instances claim without waiting for each other.
func (r *repository) Claim(ctx context.Context, names []string, lease time.Duration) (Claim, bool, error) {
	var c Claim
	err := r.pool.QueryRow(ctx, `
		UPDATE task_queue
		SET status = '`+StatusProcessing+`', attempts = attempts + 1,
		    locked_until = now() + make_interval(secs => $2), updated_at = now()
		WHERE id = (
			SELECT id FROM task_queue
			WHERE metadata->>'task' = ANY($1)
			  AND ((status = '`+StatusQueued+`' AND run_at <= now())
			    OR (status = '`+StatusProcessing+`' AND locked_until < now()))
			ORDER BY run_at
			FOR UPDATE SKIP LOCKED
			LIMIT 1)
		RETURNING id::text, metadata->>'task', metadata->'data', attempts, max_attempts`,
		names, lease.Seconds(),
	).Scan(&c.Task.ID, &c.Task.Name, &c.Data, &c.Task.Attempts, &c.Task.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, fmt.Errorf("claim task: %w", err)
	}
	return c, true, nil
}

func (r *repository) Succeed(ctx context.Context, task Task) error {
	return r.finish(ctx, task, `status = '`+StatusSucceeded+`', last_error = NULL`)
}

func (r *repository) Retry(ctx context.Context, task Task, delay time.Duration, lastError string) error {
	return r.finish(ctx, task,
		`status = '`+StatusQueued+`', run_at = now() + make_interval(secs => $3), last_error = $4`,
		delay.Seconds(), lastError)
}

func (r *repository) Fail(ctx context.Context, task Task, lastError string) error {
	return r.finish(ctx, task, `status = '`+StatusFailed+`', last_error = $3`, lastError)
}

func (r *repository) Release(ctx context.Context, task Task) error {
	return r.finish(ctx, task, `status = '`+StatusQueued+`', run_at = now(), attempts = attempts - 1`)
}

// finish applies set, a constant, to the task if this claim of it still holds.
func (r *repository) finish(ctx context.Context, task Task, set string, args ...any) error {
	if _, err := r.pool.Exec(ctx, `
		UPDATE task_queue
		SET `+set+`, locked_until = NULL, updated_at = now()
		WHERE id = $1 AND status = '`+StatusProcessing+`' AND attempts = $2`,
		append([]any{task.ID, task.Attempts}, args...)...); err != nil {
		return fmt.Errorf("save result of task %s: %w", task.ID, err)
	}
	return nil
}
