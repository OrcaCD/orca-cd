package db

import (
	"context"
	"embed"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/rs/zerolog"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var DB *gorm.DB
var logger zerolog.Logger

const sqliteFilePath = "data/hub.db"

func sqliteDSN(readOnly bool) string {
	q := url.Values{}
	// https://sqlite.org/pragma.html#pragma_busy_timeout
	q.Set("_busy_timeout", "5000") // wait up to 5 seconds if the database is locked

	// https://sqlite.org/pragma.html#pragma_foreign_keys
	q.Set("_foreign_keys", "ON") // enable foreign key constraints

	// https://sqlite.org/pragma.html#pragma_journal_mode
	q.Set("_journal_mode", "WAL") // allows concurrent reads during writes

	// https://sqlite.org/pragma.html#pragma_synchronous
	q.Set("_synchronous", "NORMAL") // safe durability guarantee with WAL

	// https://sqlite.org/pragma.html#pragma_auto_vacuum
	q.Set("_auto_vacuum", "2") // collect data for running incremental_vacuum to prevent database file from growing indefinitely

	// https://sqlite.org/pragma.html#pragma_cache_size
	q.Set("_cache_size", "-12000") // 12 MB page cache; negative value = kibibytes

	// https://sqlite.org/lang_transaction.html#deferred_immediate_and_exclusive_transactions
	// Transactions take the write lock when they begin, so they wait for other
	// writers. A deferred transaction that reads before writing fails right away
	// with SQLITE_BUSY if another connection wrote in between.
	q.Set("_txlock", "immediate")

	if readOnly {
		// https://www.sqlite.org/uri.html
		q.Set("mode", "ro") // Read-only in demo mode

		// https://sqlite.org/pragma.html#pragma_query_only
		q.Set("_query_only", "1")

		// Both pragmas write to the database file; WAL mode is persistent and already set
		q.Del("_journal_mode")
		q.Del("_auto_vacuum")
		q.Del("_txlock")
	}

	// go-sqlite3 handles the _ pragma parameters itself, but only passes URI parameters
	// like mode=ro on to SQLite if the DSN is a file: URI. Otherwise they are ignored.
	return "file:" + sqliteFilePath + "?" + q.Encode()
}

func GetSQLiteFilePath() string {
	return sqliteFilePath
}

func configureSQLitePool(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}

	// Allow maximum 10 concurrent connections (default is unlimited)
	// This allows multiple readers to access the database concurrently
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(10)

	// Set connection max lifetime to 1 hour to close connections periodically and allow SQLite to clean up resources
	sqlDB.SetConnMaxLifetime(time.Hour)

	return nil
}

func Connect(newLogger zerolog.Logger, logLevel zerolog.Level, demo bool) error {
	return connect(newLogger, logLevel, demo, !demo)
}

// ConnectWithoutBackfill opens the database without recomputing the application
// name hashes, so no encrypted data is read. The import command uses it to
// replace a database that the current APP_SECRET cannot decrypt.
func ConnectWithoutBackfill(newLogger zerolog.Logger, logLevel zerolog.Level) error {
	return connect(newLogger, logLevel, false, false)
}

func connect(newLogger zerolog.Logger, logLevel zerolog.Level, demo, backfill bool) error {
	logger = newLogger

	gormLogLevel := gormlogger.Error
	if logLevel <= zerolog.DebugLevel {
		gormLogLevel = gormlogger.Info
	}

	gormConfig := &gorm.Config{
		Logger: NewGormLogger(logger, GormLoggerConfig{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  gormLogLevel,
			IgnoreRecordNotFoundError: true,
		}),
	}

	db, err := gorm.Open(sqlite.Open(sqliteDSN(false)), gormConfig)
	if err != nil {
		return err
	}

	connected := false
	defer func() {
		if connected {
			return
		}
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
	}()

	if err := configureSQLitePool(db); err != nil {
		return err
	}

	if err := runMigrations(db); err != nil {
		return err
	}

	if !demo {
		if err := refuseDemoDatabase(db); err != nil {
			return err
		}
	}

	// Populate the application name_hash blind index for rows created before the
	// column existed. Skipped in demo mode where the database is read-only.
	if backfill {
		if err := BackfillNameHashes(context.Background(), db); err != nil {
			return err
		}
	}

	if demo {
		if err := seedDemoData(db); err != nil {
			return err
		}

		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		if err := sqlDB.Close(); err != nil {
			return err
		}

		readOnlyDB, err := gorm.Open(sqlite.Open(sqliteDSN(true)), gormConfig)
		if err != nil {
			return err
		}

		if err := configureSQLitePool(readOnlyDB); err != nil {
			return err
		}

		db = readOnlyDB
	}

	DB = db
	connected = true
	return nil
}

func runMigrations(db *gorm.DB) error {
	ctx := context.Background()

	latest, err := CurrentSchemaVersion()
	if err != nil {
		return err
	}

	if err := storeMigrationFiles(ctx, db, latest); err != nil {
		return err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}

	m, err := newMigrator(sqlDB, migrationFiles, "migrations")
	if err != nil {
		return err
	}

	version, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return err
	}
	if err == nil && version > latest {
		if err := rollBackNewerMigrations(ctx, db, version, dirty, latest); err != nil {
			return err
		}
	}

	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		return err
	}

	return nil
}

const vacuumInterval = 24 * time.Hour

var vacuumTracker struct {
	mu             sync.RWMutex
	startedAt      *time.Time
	lastRunAt      *time.Time
	lastDurationMs int64
	lastError      string
}

func StartVacuumScheduler() (stop func()) {
	now := time.Now().UTC()
	vacuumTracker.mu.Lock()
	vacuumTracker.startedAt = &now
	vacuumTracker.mu.Unlock()

	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(vacuumInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := IncrementalVacuum(); err != nil {
					logger.Error().Err(err).Msg("incremental vacuum failed")
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}

func IncrementalVacuum() error {
	start := time.Now()
	logger.Debug().Msg("Running PRAGMA incremental_vacuum(200) and wal_checkpoint(PASSIVE)")
	err := DB.Exec("PRAGMA incremental_vacuum(200)").Error
	if err == nil {
		err = DB.Exec("PRAGMA wal_checkpoint(PASSIVE)").Error
	}

	finished := time.Now().UTC()
	durationMs := time.Since(start).Milliseconds()
	vacuumTracker.mu.Lock()
	vacuumTracker.lastRunAt = &finished
	vacuumTracker.lastDurationMs = durationMs
	if err != nil {
		vacuumTracker.lastError = err.Error()
	} else {
		vacuumTracker.lastError = ""
	}
	vacuumTracker.mu.Unlock()

	return err
}

func Close() error {
	if DB == nil {
		return nil
	}
	sqlDB, err := DB.DB()
	DB = nil
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
