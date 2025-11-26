# sqlxpool

A thin, observable wrapper around `*sqlx.DB` that adds lightweight query metrics (counts, latency, error rate) while preserving the familiar `sqlx` API surface. It configures the underlying `database/sql` connection pool with sensible defaults, provides helpers for transactions and prepared statements, and exposes current pool stats.

- Package: `github.com/your-org/sqlxpool` (replace with your module path)
- Dependencies: [`github.com/jmoiron/sqlx`](https://github.com/jmoiron/sqlx)

## Features

- Simple constructor with sane connection pool defaults
- Drop-in wrappers for common `sqlx` methods:
  - `Exec`, `ExecContext`, `Get`, `GetContext`, `Select`, `SelectContext`,
    `Query`, `QueryContext`, `QueryRow`, `QueryRowContext`,
    `NamedExec`, `NamedExecContext`, `NamedQuery`, `NamedQueryContext`
  - Transactions: `BeginTx`, `BeginTxx`, `ExecTx`
  - Prepared statements: `Prepare`, `PrepareContext`, `Preparex`, `PreparexContext`, `PrepareNamed`, `PrepareNamedContext`
  - Utility: `Rebind`, `Ping`, `PingContext`, `GetDB`, `Stats`
- Built-in metrics:
  - Query count
  - Error count
  - Average latency (ms)
  - Current `database/sql` pool stats via `sql.DBStats`
- Graceful mapping for Oracle `ORA-01013` errors to `context.Canceled` for consistent cancellation handling

## Installation

```bash
go get github.com/your-org/sqlxpool
```

Replace `github.com/your-org/sqlxpool` with your actual module path.

## Quick Start

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pgx" // or your driver
	"github.com/frauelster/sqlxpool"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cfg := sqlxpool.Config{
		Name:            "main-db",
		DriverName:      "postgres",
		DSN:             "postgres://user:pass@localhost:5432/dbname?sslmode=disable",
		MaxOpenConns:    25,
		MaxIdleConns:    5,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: 1 * time.Minute,
	}

	db, err := sqlxpool.New(ctx, cfg)
	if err != nil {
		log.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	// Simple query
	var count int
	if err := db.Get(&count, "SELECT COUNT(*) FROM users"); err != nil {
		log.Printf("query error: %v", err)
	}

	// Metrics
	metrics := db.GetMetrics()
	fmt.Printf("DB: %s queries=%d errors=%d avgLatencyMs=%.3f\n",
		metrics.Name, metrics.QueryCount, metrics.ErrorCount, metrics.AvgLatencyMs)
	fmt.Printf("Pool stats: %+v\n", metrics.PoolStats)
}
```

## Configuration

The `Config` struct controls the connection and pool settings:

```go
type Config struct {
	Name            string        // logical name for observability
	DriverName      string        // e.g. "postgres", "mysql", "sqlite3", "godror"
	DSN             string        // driver-specific data source name
	MaxOpenConns    int           // defaults to 25
	MaxIdleConns    int           // defaults to 5
	ConnMaxLifetime time.Duration // defaults to 5m
	ConnMaxIdleTime time.Duration // defaults to 1m
}
```

Defaults are applied if you pass zero or negative values for the pool fields.

## Metrics

Use `GetMetrics()` to retrieve snapshot metrics:

```go
m := db.GetMetrics()

// m contains:
type Metrics struct {
	Name         string      // config.Name
	QueryCount   int64       // total queries tracked
	ErrorCount   int64       // queries that returned a non-nil error
	AvgLatencyMs float64     // average latency (microseconds converted to ms)
	PoolStats    sql.DBStats // standard database/sql stats
}
```

- `QueryCount`, `ErrorCount`, and `AvgLatencyMs` are tracked in-process.
- `PoolStats` reflects current `database/sql` pool state.
- You can reset counters (not pool stats) with `db.ResetMetrics()`.

### What is tracked

- Each call to a tracked method increments `QueryCount`.
- If the method returns a non-nil error, it increments `ErrorCount`.
- Latency is measured from call start to return (excluding `QueryRow`/`QueryRowContext` final scan since scan happens later).

### Cancellation handling

For Oracle drivers that return `ORA-01013`, the wrapper maps that error to `context.Canceled` via `oraCtxCancelErr`. This ensures consistent cancellation semantics when timeouts or cancellations occur.

## Usage Examples

### Select and Get

```go
type User struct {
	ID    int64  `db:"id"`
	Email string `db:"email"`
}

var users []User
if err := db.Select(&users, "SELECT id, email FROM users WHERE active = $1", true); err != nil {
	log.Printf("select error: %v", err)
}

var u User
if err := db.Get(&u, "SELECT id, email FROM users WHERE id = $1", 123); err != nil {
	log.Printf("get error: %v", err)
}
```

### Named queries

```go
type CreateUserParams struct {
	Email string `db:"email"`
}

res, err := db.NamedExec(
	"INSERT INTO users (email) VALUES (:email)",
	CreateUserParams{Email: "a@example.com"},
)
if err != nil {
	log.Printf("insert error: %v", err)
}
```

### Transactions

```go
err := db.ExecTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelSerializable}, func(tx *sqlx.Tx) error {
	if _, err := tx.Exec("UPDATE accounts SET balance = balance - $1 WHERE id = $2", 100, 1); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE accounts SET balance = balance + $1 WHERE id = $2", 100, 2); err != nil {
		return err
	}
	return nil
})
if err != nil {
	log.Printf("tx error: %v", err)
}
```

### Prepared statements

```go
stmt, err := db.Prepare("SELECT id, email FROM users WHERE email = $1")
if err != nil {
	log.Fatal(err)
}
defer stmt.Close()

rows, err := stmt.Query("a@example.com")
if err != nil {
	log.Fatal(err)
}
defer rows.Close()
```

### Access underlying `*sqlx.DB`

```go
raw := db.GetDB()
raw.MapperFunc(sqlx.NameMapper) // or other advanced configuration
```

## Pool stats

You can call either `db.Stats()` or use `db.GetMetrics().PoolStats`:

```go
stats := db.Stats()
fmt.Printf("MaxOpenConnections: %d OpenConnections: %d InUse: %d Idle: %d\n",
	stats.MaxOpenConnections, stats.OpenConnections, stats.InUse, stats.Idle)
```

## Error handling notes

- The wrapper returns underlying driver errors verbatim except for the Oracle cancellation mapping described above.
- For `QueryRow`/`QueryRowContext`, errors only occur on `Scan`, so latency is recorded without the error status in those methods.

## Versioning and Releases with GoReleaser

This repository is a library. GoReleaser can still help you automate:
- Tag-based releases
- Generating checksums and changelogs
- Creating GitHub/GitLab releases
- Running tests as part of the release pipeline

Add a `.goreleaser.yaml` at the repository root similar to:

```yaml
# .goreleaser.yaml
project_name: sqlxpool

before:
  hooks:
    - go mod tidy
    - go test ./...

builds:
  # Library-only: we typically don't produce binaries.
  # Keep builds empty or add minimal dummy builds if you need artifacts.
  # For pure library release, you can omit this section.
  - id: noop
    dir: .
    main: ./cmd/noop
    goos: [darwin, linux, windows]
    goarch: [amd64, arm64]
    # If you don't have a cmd package, remove the entire 'builds' section.

checksum:
  name_template: "checksums.txt"
  algorithm: sha256

changelog:
  use: github
  sort: asc
  filters:
    exclude:
      - "^docs:"
      - "^test:"

release:
  # Configure your release target (GitHub shown below)
  github:
    owner: frauelster
    name: sqlxpool
  # For GitLab, use 'gitlab' block instead

# If you have no binaries, consider artifacts like source archives.
archives:
  - format: tar.gz
    files:
      - "**/*.go"
      - go.mod
      - go.sum
      - README.md
```

Notes:
- Libraries don’t need binary builds; GoReleaser is still helpful to automate changelog generation, checksums, and creating releases from tags.
- If you don’t have `./cmd/` packages, remove the `builds` section entirely.
- Ensure your CI has `GORELEASER` access tokens configured for GitHub/GitLab releases.

### Releasing

- Tag a version:
  ```bash
  git tag v0.1.0
  git push origin v0.1.0
  ```
- Run locally (dry run):
  ```bash
  goreleaser release --skip-publish --rm-dist
  ```
- In CI:
  ```bash
  goreleaser release --rm-dist
  ```

## Testing

```bash
go test ./...
```

Consider adding integration tests against your target driver(s) with containerized databases, and unit tests for metrics behaviors.

## Compatibility

- Go 1.20+
- Any `database/sql`-compatible driver supported by `sqlx` (Postgres, MySQL, SQLite, Oracle, etc.)

## Contributing

- Open issues or PRs with clear descriptions.
- Keep the wrapper thin; favor `sqlx` semantics and avoid surprising behaviors.
- If you add driver-specific tweaks, keep them opt-in and documented.

## License

MIT (or your chosen license). Add a `LICENSE` file to the repository.

## FAQ

- Is this a pool?  
  It configures and uses the standard `database/sql` pool via `sqlx.DB`. No custom pool implementation is added.

- Do I need to migrate from `sqlx`?  
  No. This is a drop-in wrapper. You can switch back to `sqlx.DB` with `db.GetDB()` if needed.

- Does it add tracing/logging?  
  It adds in-memory counters and latency. For tracing/logging, integrate with your existing observability stack around the wrapper.
