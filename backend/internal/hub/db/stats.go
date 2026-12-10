package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"gorm.io/gorm"
)

type PoolStats struct {
	MaxOpen        int
	Open           int
	InUse          int
	Idle           int
	WaitCount      int64
	WaitDurationMs int64
}

type DatabaseStats struct {
	SizeBytes        int64
	WALBytes         int64
	FreelistPages    int64
	ReclaimableBytes int64
	SchemaVersion    int64
	SchemaDirty      bool
	Pool             PoolStats
}

type VacuumStatus struct {
	IntervalSeconds int64
	StartedAt       *time.Time
	LastRunAt       *time.Time
	LastDurationMs  int64
	LastError       string
}

type schemaMigrationRow struct {
	Version int64
	Dirty   bool
}

// Stats returns a read-only snapshot of SQLite storage, schema version, and pool metrics.
func Stats(ctx context.Context) (DatabaseStats, error) {
	if DB == nil {
		return DatabaseStats{}, errors.New("database is not connected")
	}

	var out DatabaseStats

	sqlDB, err := DB.DB()
	if err != nil {
		return DatabaseStats{}, err
	}
	pool := sqlDB.Stats()
	out.Pool = PoolStats{
		MaxOpen:        pool.MaxOpenConnections,
		Open:           pool.OpenConnections,
		InUse:          pool.InUse,
		Idle:           pool.Idle,
		WaitCount:      pool.WaitCount,
		WaitDurationMs: pool.WaitDuration.Milliseconds(),
	}

	var pageSize, freelistCount int64
	if err := DB.WithContext(ctx).Raw("PRAGMA page_size").Scan(&pageSize).Error; err != nil {
		return DatabaseStats{}, err
	}
	if err := DB.WithContext(ctx).Raw("PRAGMA freelist_count").Scan(&freelistCount).Error; err != nil {
		return DatabaseStats{}, err
	}
	out.FreelistPages = freelistCount
	out.ReclaimableBytes = freelistCount * pageSize

	mainFile, err := gorm.G[databaseFile](DB).
		Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").
		First(ctx)
	if err == nil && mainFile.File != "" {
		cleanPath := filepath.Clean(mainFile.File)
		if info, statErr := os.Stat(cleanPath); statErr == nil {
			out.SizeBytes = info.Size()
		}
		if walInfo, walErr := os.Stat(cleanPath + "-wal"); walErr == nil {
			out.WALBytes = walInfo.Size()
		}
	}

	row, err := gorm.G[schemaMigrationRow](DB).
		Raw("SELECT version, dirty FROM schema_migrations LIMIT 1").
		First(ctx)
	if err == nil {
		out.SchemaVersion = row.Version
		out.SchemaDirty = row.Dirty
	}

	return out, nil
}

// VacuumStats returns the last observed state of the periodic database vacuum job.
func VacuumStats() VacuumStatus {
	vacuumTracker.mu.RLock()
	defer vacuumTracker.mu.RUnlock()

	var startedAt, lastRunAt *time.Time
	if vacuumTracker.startedAt != nil {
		t := *vacuumTracker.startedAt
		startedAt = &t
	}
	if vacuumTracker.lastRunAt != nil {
		t := *vacuumTracker.lastRunAt
		lastRunAt = &t
	}
	return VacuumStatus{
		IntervalSeconds: int64(vacuumInterval / time.Second),
		StartedAt:       startedAt,
		LastRunAt:       lastRunAt,
		LastDurationMs:  vacuumTracker.lastDurationMs,
		LastError:       vacuumTracker.lastError,
	}
}
