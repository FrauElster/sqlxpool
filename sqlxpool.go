package sqlxpool

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
)

// Config holds the database configuration
type Config struct {
	Name            string
	DriverName      string
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

// DB is a thin wrapper around sqlx.DB for observability and stats
type DB struct {
	db     *sqlx.DB
	config Config

	// Observability metrics
	queryCount   atomic.Int64
	errorCount   atomic.Int64
	totalLatency atomic.Int64 // microseconds
}

// New creates a new database connection pool
func New(ctx context.Context, config Config) (*DB, error) {
	if config.Name == "" {
		return nil, fmt.Errorf("database name cannot be empty")
	}
	if config.DriverName == "" {
		return nil, fmt.Errorf("driver name cannot be empty")
	}
	if config.DSN == "" {
		return nil, fmt.Errorf("DSN cannot be empty")
	}

	// Set sensible defaults
	if config.MaxOpenConns <= 0 {
		config.MaxOpenConns = 25
	}
	if config.MaxIdleConns <= 0 {
		config.MaxIdleConns = 5
	}
	if config.ConnMaxLifetime <= 0 {
		config.ConnMaxLifetime = 5 * time.Minute
	}
	if config.ConnMaxIdleTime <= 0 {
		config.ConnMaxIdleTime = 1 * time.Minute
	}

	// Open connection with context
	db, err := sqlx.ConnectContext(ctx, config.DriverName, config.DSN)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database %s: %w", config.Name, err)
	}

	// Configure connection pool - let database/sql handle everything else
	db.SetMaxOpenConns(config.MaxOpenConns)
	db.SetMaxIdleConns(config.MaxIdleConns)
	db.SetConnMaxLifetime(config.ConnMaxLifetime)
	db.SetConnMaxIdleTime(config.ConnMaxIdleTime)

	return &DB{
		db:     db,
		config: config,
	}, nil
}

// trackQuery records metrics for a query operation
func (p *DB) trackQuery(start time.Time, err error) {
	p.queryCount.Add(1)
	if err != nil {
		p.errorCount.Add(1)
	}
	p.totalLatency.Add(time.Since(start).Microseconds())
}

// Metrics returns current database metrics
type Metrics struct {
	Name         string
	QueryCount   int64
	ErrorCount   int64
	AvgLatencyMs float64
	PoolStats    sql.DBStats
}

// GetMetrics returns current metrics
func (p *DB) GetMetrics() Metrics {
	queries := p.queryCount.Load()
	totalLatency := p.totalLatency.Load()

	avgLatency := 0.0
	if queries > 0 {
		avgLatency = float64(totalLatency) / float64(queries) / 1000.0 // convert to ms
	}

	return Metrics{
		Name:         p.config.Name,
		QueryCount:   queries,
		ErrorCount:   p.errorCount.Load(),
		AvgLatencyMs: avgLatency,
		PoolStats:    p.db.Stats(),
	}
}

// ResetMetrics resets the query metrics (not pool stats)
func (p *DB) ResetMetrics() {
	p.queryCount.Store(0)
	p.errorCount.Store(0)
	p.totalLatency.Store(0)
}

// GetDB returns the underlying sqlx.DB
func (p *DB) GetDB() *sqlx.DB {
	return p.db
}

// Stats returns database pool statistics
func (p *DB) Stats() sql.DBStats {
	return p.db.Stats()
}

// Ping verifies connection is alive
func (p *DB) Ping() error {
	return p.db.Ping()
}

// PingContext verifies connection is alive with context
func (p *DB) PingContext(ctx context.Context) error {
	return p.db.PingContext(ctx)
}

// Close closes the database connection pool
func (p *DB) Close() error {
	return p.db.Close()
}

// Query execution methods with metrics tracking

// Exec executes a query without returning any rows
func (p *DB) Exec(query string, args ...any) (sql.Result, error) {
	start := time.Now()
	result, err := p.db.Exec(query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return result, err
}

// ExecContext executes a query without returning any rows with context
func (p *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	start := time.Now()
	result, err := p.db.ExecContext(ctx, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return result, err
}

// Get gets a single row
func (p *DB) Get(dest any, query string, args ...any) error {
	start := time.Now()
	err := p.db.Get(dest, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return err
}

// GetContext gets a single row with context
func (p *DB) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	start := time.Now()
	err := p.db.GetContext(ctx, dest, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return err
}

// Select selects multiple rows
func (p *DB) Select(dest any, query string, args ...any) error {
	start := time.Now()
	err := p.db.Select(dest, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return err
}

// SelectContext selects multiple rows with context
func (p *DB) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	start := time.Now()
	err := p.db.SelectContext(ctx, dest, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return err
}

// Query executes a query that returns rows
func (p *DB) Query(query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := p.db.Query(query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return rows, err
}

// QueryContext executes a query that returns rows with context
func (p *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := p.db.QueryContext(ctx, query, args...)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return rows, err
}

// QueryRow executes a query that returns at most one row
func (p *DB) QueryRow(query string, args ...any) *sql.Row {
	start := time.Now()
	row := p.db.QueryRow(query, args...)
	// Note: can't track error here as Row.Scan() hasn't been called yet
	p.trackQuery(start, nil)
	return row
}

// QueryRowContext executes a query that returns at most one row with context
func (p *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := p.db.QueryRowContext(ctx, query, args...)
	p.trackQuery(start, nil)
	return row
}

// Rebind transforms a query from QUESTION to the DB driver's bindvar type
func (p *DB) Rebind(query string) string {
	return p.db.Rebind(query)
}

// NamedExec executes a named query
func (p *DB) NamedExec(query string, arg any) (sql.Result, error) {
	start := time.Now()
	result, err := p.db.NamedExec(query, arg)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return result, err
}

// NamedExecContext executes a named query with context
func (p *DB) NamedExecContext(ctx context.Context, query string, arg any) (sql.Result, error) {
	start := time.Now()
	result, err := p.db.NamedExecContext(ctx, query, arg)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return result, err
}

// NamedQuery executes a named query that returns rows
func (p *DB) NamedQuery(query string, arg any) (*sqlx.Rows, error) {
	start := time.Now()
	rows, err := p.db.NamedQuery(query, arg)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return rows, err
}

// NamedQueryContext executes a named query that returns rows with context
func (p *DB) NamedQueryContext(ctx context.Context, query string, arg any) (*sqlx.Rows, error) {
	start := time.Now()
	rows, err := p.db.NamedQueryContext(ctx, query, arg)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return rows, err
}

// Transaction support

// BeginTx starts a transaction with options
func (p *DB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	start := time.Now()
	tx, err := p.db.BeginTx(ctx, opts)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return tx, err
}

// BeginTxx starts a sqlx transaction with options
func (p *DB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, error) {
	start := time.Now()
	tx, err := p.db.BeginTxx(ctx, opts)
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return tx, err
}

// ExecTx executes a function within a transaction with automatic rollback
func (p *DB) ExecTx(ctx context.Context, opts *sql.TxOptions, fn func(*sqlx.Tx) error) error {
	start := time.Now()

	tx, err := p.db.BeginTxx(ctx, opts)
	err = oraCtxCancelErr(err)
	if err != nil {
		p.trackQuery(start, err)
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r)
		}
	}()

	if err := fn(tx); err != nil {
		tx.Rollback()
		p.trackQuery(start, err)
		return err
	}

	err = tx.Commit()
	err = oraCtxCancelErr(err)
	p.trackQuery(start, err)
	return err
}

// Prepared statements

// Prepare creates a prepared statement
func (p *DB) Prepare(query string) (*sql.Stmt, error) {
	stmt, err := p.db.Prepare(query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

// PrepareContext creates a prepared statement with context
func (p *DB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	stmt, err := p.db.PrepareContext(ctx, query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

// Preparex creates a sqlx prepared statement
func (p *DB) Preparex(query string) (*sqlx.Stmt, error) {
	stmt, err := p.db.Preparex(query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

// PreparexContext creates a sqlx prepared statement with context
func (p *DB) PreparexContext(ctx context.Context, query string) (*sqlx.Stmt, error) {
	stmt, err := p.db.PreparexContext(ctx, query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

// PrepareNamed creates a named prepared statement
func (p *DB) PrepareNamed(query string) (*sqlx.NamedStmt, error) {
	stmt, err := p.db.PrepareNamed(query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

// PrepareNamedContext creates a named prepared statement with context
func (p *DB) PrepareNamedContext(ctx context.Context, query string) (*sqlx.NamedStmt, error) {
	stmt, err := p.db.PrepareNamedContext(ctx, query)
	err = oraCtxCancelErr(err)
	return stmt, err
}

func oraCtxCancelErr(err error) error {
	if err == nil {
		return nil
	}

	if strings.Contains(err.Error(), "ORA-01013") {
		return context.Canceled
	}
	return err
}
