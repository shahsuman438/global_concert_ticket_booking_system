---
name: go-coding-guidelines
description: Use when writing, reviewing or refactoring Go code. Covers layout, naming, errors, context, concurrency, APIs, testing, logging, security and performance.
---

# Go Coding Guidelines

## How to apply

1. Read `go.mod` first. Use only features the declared Go version supports.
2. Existing project conventions win over this document. Point out a conflict, don't silently rewrite.
3. Keep changes scoped to the task. No drive-by refactors.
4. Prefer the standard library. Justify every new dependency.
5. Before finishing, run the checks at the end and report anything that failed or was skipped.

## Project layout

- `cmd/<binary>/main.go` only wires things up: config, dependencies, signals, shutdown.
- Put private code in `internal/`. Add `pkg/` only if the repo already uses it.
- Organise packages by domain (`billing`, `inventory`), not by layer (`models`, `utils`, `helpers`).
- Start small. Split a package when it has a clear second responsibility.

## Naming

- Packages: short, lowercase, no underscores. Avoid stutter: `user.Service`, not `user.UserService`.
- Initialisms keep one case: `ID`, `URL`, `HTTP`, `userID`.
- Short names for short scopes (`i`, `r`, `ctx`), descriptive names for wider ones.
- Receivers: 1-2 letters, consistent across the type. Never `this` or `self`.
- Getters drop `Get`: `Name()`, not `GetName()`.
- Sentinel errors are `ErrNotFound`; error types are `ValidationError`.

## Functions and types

- Return early; keep the happy path unindented.
- Make the zero value useful where practical.
- Use an options struct when parameters grow past three or four. Use functional options only for public APIs that will evolve.
- Use pointer receivers when the method mutates, the struct is large or it holds a lock. Don't mix receiver kinds on one type.
- Avoid mutable package-level state and side effects in `init()`.

## Interfaces

- Define interfaces in the consuming package, not next to the implementation.
- Keep them to one to three methods.
- Accept interfaces, return concrete types.
- Don't add an interface until there is a second implementation or a real test seam.
- Use generics when the same logic serves several types, not to replace a simple interface.

## Errors

- Handle every error. A deliberate `_ =` needs a comment saying why.
- Wrap with context and `%w`: `fmt.Errorf("load order %s: %w", id, err)`.
- Messages are lowercase, without trailing punctuation or "failed to" chains.
- Compare with `errors.Is` and `errors.As`, never by string.
- Handle an error once: either log it or return it.
- `%w` makes the wrapped error part of your API. Use `%v` to hide internals.
- No `panic` for expected failures. Reserve it for programmer errors and startup invariants.

```go
func (s *Service) Order(ctx context.Context, id string) (*Order, error) {
	o, err := s.repo.Find(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOrderNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find order %s: %w", id, err)
	}
	return o, nil
}
```

## Context

- `ctx context.Context` is the first parameter of anything that does I/O or blocks.
- Don't store it in a struct or pass `nil`.
- Always `defer cancel()` after creating a derived context.
- Use context values only for request-scoped data such as trace IDs.

## Concurrency

- Write synchronous code by default; let the caller add concurrency.
- Every goroutine needs an owner, an exit condition and a way to report errors.
- Bound fan-out (`errgroup.SetLimit` or a worker pool).
- The sender closes the channel, never the receiver.
- Use a mutex to protect state, channels to transfer ownership or signal.
- Never copy a struct containing a `sync.Mutex`.

```go
g, ctx := errgroup.WithContext(ctx)
g.SetLimit(8)
for _, id := range ids {
	g.Go(func() error { // Go 1.22+ gives each iteration its own id
		return process(ctx, id)
	})
}
if err := g.Wait(); err != nil {
	return fmt.Errorf("process batch: %w", err)
}
```

## HTTP, databases and resources

- Set timeouts on `http.Server` and `http.Client`; don't use `http.DefaultClient` in production.
- Close response bodies and `rows`; check `rows.Err()`.
- `defer` cleanup right after the error check. Don't `defer` inside long loops.
- On writes, check the error from `Close`.
- Use parameterised queries only. Pass context (`QueryContext`, `ExecContext`).
- Roll back transactions with `defer tx.Rollback()`, then commit explicitly.
- Shut down gracefully with `signal.NotifyContext` and `Server.Shutdown`.

## Logging and observability

- Use structured logging (`log/slog` on Go 1.21+) unless the project uses another logger.
- Use constant messages with variable data as attributes.
- Never log secrets, tokens or personal data.
- Propagate trace and request IDs through context.

## Configuration and security

- Load config once at startup, validate it and fail fast.
- No secrets in code or in the repo.
- Validate and size-limit external input (`http.MaxBytesReader`).
- Use `crypto/rand` for anything security-related.
- Run `govulncheck` when dependencies change.

## AWS (SDK for Go v2)

- Create clients once and reuse them.
- Pass the request context to every call.
- Use paginators for list operations.
- Match errors with `errors.As` against the service's typed errors.
- In Lambda, initialise clients outside the handler.

## Testing

- Table-driven tests with `t.Run` for multiple cases.
- Test behaviour through the public API, not private details.
- Failure messages show input, got and want.
- Mark helpers with `t.Helper()`; clean up with `t.Cleanup`.
- Prefer small hand-written fakes over heavy mocking.
- No `time.Sleep` for synchronisation.
- Keep integration tests separate (build tag or `testing.Short()`).
- Add a failing test before fixing a bug. Fuzz parsers and decoders.

## Performance

- Measure first with benchmarks and `pprof`; compare runs with `benchstat`.
- Preallocate slices and maps when the size is known.
- Use `strings.Builder` in loops.
- Don't trade readability for unmeasured gains.

## Documentation

- Every exported identifier has a doc comment starting with its name.
- Comments explain why, not what.

## Checks before finishing

```sh
gofmt -l .        # should print nothing
go vet ./...
go test -race ./...
golangci-lint run # if the project configures it
govulncheck ./... # if dependencies changed
```

## Review checklist

- [ ] Errors are handled once and wrapped with useful context
- [ ] No goroutine can leak; fan-out is bounded
- [ ] Context and timeouts cover all I/O
- [ ] Resources are closed
- [ ] New behaviour and failure paths are tested
- [ ] No secrets or personal data in code or logs