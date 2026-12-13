-- Work to run after the transaction that caused it has committed.
CREATE TABLE task_queue (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Names the task and carries its input. IDs only, never personal data.
    metadata     jsonb       NOT NULL CHECK (COALESCE(metadata->>'task', '') <> ''),
    status       text        NOT NULL DEFAULT 'queued'
                             CHECK (status IN ('queued', 'processing', 'succeeded', 'failed')),
    attempts     integer     NOT NULL DEFAULT 0,
    max_attempts integer     NOT NULL DEFAULT 3 CHECK (max_attempts > 0),
    run_at       timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    last_error   text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX task_queue_due_idx ON task_queue (run_at) WHERE status = 'queued';
CREATE INDEX task_queue_lease_idx ON task_queue (locked_until) WHERE status = 'processing';
