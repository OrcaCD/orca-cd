package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
)

func TestStats_ReturnsFileSchemaAndPoolMetrics(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o750); err != nil {
		t.Fatalf("failed to create data dir: %v", err)
	}

	if err := Connect(zerolog.Nop(), zerolog.InfoLevel, false); err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	t.Cleanup(func() { _ = Close() })

	stats, err := Stats(t.Context())
	if err != nil {
		t.Fatalf("Stats() returned error: %v", err)
	}

	if stats.SizeBytes <= 0 {
		t.Errorf("expected positive SizeBytes, got %d", stats.SizeBytes)
	}
	if stats.SchemaVersion <= 0 {
		t.Errorf("expected positive SchemaVersion, got %d", stats.SchemaVersion)
	}
	if stats.SchemaDirty {
		t.Errorf("expected SchemaDirty=false, got true")
	}
	if stats.Pool.MaxOpen != 10 {
		t.Errorf("expected Pool.MaxOpen=10, got %d", stats.Pool.MaxOpen)
	}
}

func TestStats_NilDBReturnsError(t *testing.T) {
	prev := DB
	DB = nil
	t.Cleanup(func() { DB = prev })

	if _, err := Stats(t.Context()); err == nil {
		t.Fatal("expected error when DB is nil")
	}
}

func TestVacuumStats_TracksIncrementalVacuum(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o750); err != nil {
		t.Fatalf("failed to create data dir: %v", err)
	}

	if err := Connect(zerolog.Nop(), zerolog.InfoLevel, false); err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	t.Cleanup(func() { _ = Close() })

	vacuumTracker.mu.Lock()
	vacuumTracker.startedAt = nil
	vacuumTracker.lastRunAt = nil
	vacuumTracker.lastDurationMs = 0
	vacuumTracker.lastError = ""
	vacuumTracker.mu.Unlock()

	stop := StartVacuumScheduler()
	t.Cleanup(stop)

	before := VacuumStats()
	if before.StartedAt == nil {
		t.Fatal("expected StartedAt to be set by StartVacuumScheduler")
	}
	if before.LastRunAt != nil {
		t.Fatalf("expected LastRunAt to be nil before first vacuum, got %v", before.LastRunAt)
	}
	if before.IntervalSeconds != 86400 {
		t.Errorf("expected IntervalSeconds=86400, got %d", before.IntervalSeconds)
	}

	if err := IncrementalVacuum(); err != nil {
		t.Fatalf("IncrementalVacuum() failed: %v", err)
	}

	after := VacuumStats()
	if after.LastRunAt == nil {
		t.Fatal("expected LastRunAt to be populated after IncrementalVacuum")
	}
	if after.LastError != "" {
		t.Errorf("expected empty LastError, got %q", after.LastError)
	}
}
