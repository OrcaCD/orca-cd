package healthhistory

import (
	"fmt"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
)

func benchmarkHealthChanges(count int, serviceCount int, flapping bool, from time.Time) []models.ApplicationHealthChange {
	services := make([]models.ServiceHealth, serviceCount)
	for i := range services {
		services[i] = models.ServiceHealth{
			Name:   fmt.Sprintf("service-%02d", serviceCount-i),
			Status: models.Degraded,
		}
	}

	changes := make([]models.ApplicationHealthChange, count)
	step := time.Minute
	for i := range changes {
		status := models.Healthy
		if flapping {
			// Consecutive failing transitions merge into long incidents.
			switch i % 5 {
			case 0:
				status = models.Healthy
			case 1, 2:
				status = models.Degraded
			case 3:
				status = models.Unhealthy
			case 4:
				status = models.Stopped
			}
		} else if i%2 == 1 {
			status = models.Unhealthy
		}

		var changeServices []models.ServiceHealth
		if isFailing(status) {
			changeServices = services
		}
		changes[i] = models.ApplicationHealthChange{
			Status:    status,
			Services:  changeServices,
			ChangedAt: from.Add(time.Duration(i) * step),
		}
	}
	return changes
}

func BenchmarkBuildSegments(b *testing.B) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, n := range []int{100, 1000, 10000} {
		from := now.Add(-time.Duration(n+1) * time.Minute)
		changes := benchmarkHealthChanges(n, 4, true, from)
		b.Run(fmt.Sprintf("changes=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildSegments(changes, from, now)
			}
		})
	}
}

func BenchmarkBuildBuckets(b *testing.B) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	from := now.Add(-30 * 24 * time.Hour)
	for _, n := range []int{100, 1000, 10000} {
		changes := benchmarkHealthChanges(n, 4, true, from)
		segments := buildSegments(changes, from, now)
		b.Run(fmt.Sprintf("changes=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildBuckets(segments, from, now, 12*time.Hour)
			}
		})
	}
}

func BenchmarkBuildIncidents(b *testing.B) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		changes  int
		services int
	}{
		{"changes=100_services=5", 100, 5},
		{"changes=1000_services=10", 1000, 10},
		{"changes=5000_services=20", 5000, 20},
	} {
		from := now.Add(-time.Duration(tc.changes+1) * time.Minute)
		changes := benchmarkHealthChanges(tc.changes, tc.services, true, from)
		segments := buildSegments(changes, from, now)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = buildIncidents(segments, now)
			}
		})
	}
}
