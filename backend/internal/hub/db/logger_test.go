package db

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestTraceFormatsOnlyLoggedQueries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		level   gormlogger.LogLevel
		err     error
		elapsed time.Duration
		want    string
	}{
		{"normal", gormlogger.Error, nil, 0, ""},
		{"ignored", gormlogger.Error, gorm.ErrRecordNotFound, 0, ""},
		{"silent", gormlogger.Silent, errors.New("failed"), 0, ""},
		{"error", gormlogger.Error, errors.New("failed"), 0, "query error"},
		{"slow", gormlogger.Warn, nil, 2 * time.Hour, "slow query"},
		{"debug", gormlogger.Info, nil, 0, "query"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			log := NewGormLogger(zerolog.New(&output), GormLoggerConfig{
				LogLevel: tc.level, SlowThreshold: time.Hour, IgnoreRecordNotFoundError: true,
			})
			calls := 0
			log.Trace(t.Context(), time.Now().Add(-tc.elapsed), func() (string, int64) {
				calls++
				return "SELECT 1", 1
			}, tc.err)
			if tc.want == "" {
				if calls != 0 || output.Len() != 0 {
					t.Fatalf("unexpected formatting or logging: %d calls, %s", calls, output.String())
				}
			} else if calls != 1 || !bytes.Contains(output.Bytes(), []byte(tc.want)) || !bytes.Contains(output.Bytes(), []byte("SELECT 1")) {
				t.Fatalf("expected one %q log, got %d calls, %s", tc.want, calls, output.String())
			}
		})
	}
}
