package queue

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charledeon77/gostack-framework/framework/contract"
)

// mockJob is a simple job used for testing.
type mockJob struct {
	processed int32
	shouldErr bool
	name      string
}

func (m *mockJob) Handle() error {
	if m.shouldErr {
		return errors.New("simulated job error")
	}
	atomic.AddInt32(&m.processed, 1)
	return nil
}

func (m *mockJob) Name() string {
	return m.name
}

func TestMemoryQueue_PushAndProcess(t *testing.T) {
	q := NewMemoryQueue(10)
	q.StartWorkers(2)

	job1 := &mockJob{name: "Job1"}
	job2 := &mockJob{name: "Job2"}

	err := q.Push(job1)
	if err != nil {
		t.Fatalf("Failed to push job1: %v", err)
	}
	err = q.Push(job2)
	if err != nil {
		t.Fatalf("Failed to push job2: %v", err)
	}

	// wait for processing
	time.Sleep(100 * time.Millisecond)

	if atomic.LoadInt32(&job1.processed) != 1 {
		t.Errorf("Expected job1 to be processed once, got %d", atomic.LoadInt32(&job1.processed))
	}
	if atomic.LoadInt32(&job2.processed) != 1 {
		t.Errorf("Expected job2 to be processed once, got %d", atomic.LoadInt32(&job2.processed))
	}

	err = q.Close()
	if err != nil {
		t.Fatalf("Failed to close queue: %v", err)
	}
}

func TestMemoryQueue_PushDelayed(t *testing.T) {
	q := NewMemoryQueue(10)
	q.StartWorkers(1)

	job := &mockJob{name: "DelayedJob"}
	err := q.PushDelayed(job, 100*time.Millisecond)
	if err != nil {
		t.Fatalf("Failed to push delayed job: %v", err)
	}

	// initially not processed
	if atomic.LoadInt32(&job.processed) != 0 {
		t.Errorf("Job processed too early")
	}

	// wait longer than delay to allow goroutine worker scheduling
	time.Sleep(400 * time.Millisecond)

	if atomic.LoadInt32(&job.processed) != 1 {
		t.Errorf("Expected delayed job to be processed once, got %d", atomic.LoadInt32(&job.processed))
	}

	q.Close()
}

// retryableMockJob is a mock job that implements contract.Retryable and always fails.
type retryableMockJob struct {
	processedCount int32
	maxAttempts    int
}

func (r *retryableMockJob) Handle() error {
	atomic.AddInt32(&r.processedCount, 1)
	return errors.New("simulated retryable job failure")
}

func (r *retryableMockJob) Name() string {
	return "RetryableMockJob"
}

func (r *retryableMockJob) MaxAttempts() int {
	return r.maxAttempts
}

func TestMemoryQueue_Retry(t *testing.T) {
	q := NewMemoryQueue(10)
	q.BackoffFactor = 5 * time.Millisecond // fast backoff for testing
	q.StartWorkers(2)

	job := &retryableMockJob{
		maxAttempts: 3,
	}

	err := q.Push(job)
	if err != nil {
		t.Fatalf("Failed to push job: %v", err)
	}

	// Wait for retries to run (1st run + 2 retries = 3 total runs)
	// Backoff durations:
	// - 1st failure: 2 * 5ms = 10ms
	// - 2nd failure: 4 * 5ms = 20ms
	// Total wait needs to cover ~50-100ms.
	time.Sleep(150 * time.Millisecond)

	count := atomic.LoadInt32(&job.processedCount)
	if count != 3 {
		t.Errorf("Expected job to be processed exactly 3 times (1 initial + 2 retries), got %d", count)
	}

	q.Close()
}

type mockQueueContractDB struct {
	raw *sql.DB
}

func (m *mockQueueContractDB) Connect() error                                                   { return nil }
func (m *mockQueueContractDB) Query(string, ...any) (any, error)                                { return nil, nil }
func (m *mockQueueContractDB) QueryContext(context.Context, string, ...any) (any, error)        { return nil, nil }
func (m *mockQueueContractDB) Exec(string, ...any) error                                        { return nil }
func (m *mockQueueContractDB) ExecContext(context.Context, string, ...any) error                { return nil }
func (m *mockQueueContractDB) BeginTx() (contract.Tx, error)                                    { return nil, nil }
func (m *mockQueueContractDB) Driver() string                                                   { return "sqlite" }
func (m *mockQueueContractDB) Close() error                                                     { return nil }

type mockQueueContractDBWithSQL struct {
	mockQueueContractDB
}

func (m *mockQueueContractDBWithSQL) DB() *sql.DB { return m.raw }

type stubQueueDriver struct{}

func (d *stubQueueDriver) Open(_ string) (driver.Conn, error) { return nil, errors.New("stub") }

func TestNewDatabaseQueueFrom(t *testing.T) {
	if _, err := NewDatabaseQueueFrom(nil, "", "", "", 0); err == nil {
		t.Fatal("expected error for nil contract.Database")
	}

	var unsupported contract.Database = &mockQueueContractDB{}
	if _, err := NewDatabaseQueueFrom(unsupported, "", "", "", 0); err == nil {
		t.Fatal("expected error for contract.Database without DB() *sql.DB")
	}

	var nilRaw contract.Database = &mockQueueContractDBWithSQL{}
	if _, err := NewDatabaseQueueFrom(nilRaw, "", "", "", 0); err == nil {
		t.Fatal("expected error for contract.Database returning nil *sql.DB")
	}

	driverName := "stub_queue_driver_" + t.Name()
	sql.Register(driverName, &stubQueueDriver{})
	rawDB, err := sql.Open(driverName, "")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	defer rawDB.Close()

	var db contract.Database = &mockQueueContractDBWithSQL{
		mockQueueContractDB: mockQueueContractDB{raw: rawDB},
	}
	q, err := NewDatabaseQueueFrom(db, "jobs", "failed_jobs", "emails", time.Second)
	if err != nil {
		t.Fatalf("unexpected error constructing DatabaseQueue from contract.Database: %v", err)
	}
	if q == nil {
		t.Fatal("expected non-nil *DatabaseQueue")
	}
	if q.ph(1) != "?" {
		t.Fatalf("expected sqlite driver to use '?' placeholder, got %q", q.ph(1))
	}

	// Postgres driver name via contract.Database.Driver() must emit $1, $2, ...
	var pgDB contract.Database = &mockQueuePostgresDB{raw: rawDB}
	pgQueue, err := NewDatabaseQueueFrom(pgDB, "jobs", "failed_jobs", "emails", time.Second)
	if err != nil {
		t.Fatalf("NewDatabaseQueueFrom(postgres) failed: %v", err)
	}
	if got := pgQueue.phs(3); got != "$1, $2, $3" {
		t.Fatalf("expected postgres placeholders '$1, $2, $3', got %q", got)
	}

	// Direct NewDatabaseQueue with lib/pq or pgx/stdlib driver type names must also emit $1
	for _, drvType := range []string{"*pq.driver", "*stdlib.driver"} {
		qDirect := &DatabaseQueue{driver: drvType}
		if got := qDirect.ph(1); got != "$1" {
			t.Fatalf("driver type %q: expected '$1', got %q", drvType, got)
		}
	}
	for _, drvType := range []string{"mysql", "sqlite", "*mysql.MySQLDriver"} {
		qOther := &DatabaseQueue{driver: drvType}
		if got := qOther.ph(1); got != "?" {
			t.Fatalf("non-postgres driver %q: expected '?', got %q", drvType, got)
		}
	}
}

type mockQueuePostgresDB struct {
	raw *sql.DB
}

func (m *mockQueuePostgresDB) Connect() error                                            { return nil }
func (m *mockQueuePostgresDB) Query(string, ...any) (any, error)                         { return nil, nil }
func (m *mockQueuePostgresDB) QueryContext(context.Context, string, ...any) (any, error) { return nil, nil }
func (m *mockQueuePostgresDB) Exec(string, ...any) error                                 { return nil }
func (m *mockQueuePostgresDB) ExecContext(context.Context, string, ...any) error         { return nil }
func (m *mockQueuePostgresDB) BeginTx() (contract.Tx, error)                             { return nil, nil }
func (m *mockQueuePostgresDB) Driver() string                                            { return "postgres" }
func (m *mockQueuePostgresDB) Close() error                                              { return nil }
func (m *mockQueuePostgresDB) DB() *sql.DB                                               { return m.raw }
