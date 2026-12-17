package routes

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"gorm.io/gorm"
)

func BenchmarkDashboard(b *testing.B) {
	for _, sizeKiB := range []int{0, 64, 256} {
		b.Run(fmt.Sprintf("%dKiB", sizeKiB), func(b *testing.B) {
			setupMigratedDB(b)
			repo := seedTestRepository(b, "https://github.com/owner/repo")
			agent := seedTestAgent(b, "agent")
			for i := range 32 {
				app := seedTestApplication(b, repo.Id, agent.Id, fmt.Sprintf("app-%d", i))
				seedActivityEvent(b, app.Id, models.ApplicationEventSucceeded, time.Now())
			}
			if sizeKiB > 0 {
				files, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config": make([]byte, sizeKiB<<10)})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := gorm.G[models.Application](db.DB).Where("agent_id = ?", agent.Id).
					Updates(b.Context(), models.Application{AdditionalFilePaths: []string{"config"}, AdditionalFiles: files}); err != nil {
					b.Fatal(err)
				}
			}

			router := newAdminRouter()
			router.GET("/applications", ListApplicationsHandler)
			router.GET("/activity", ApplicationActivityHandler)
			for _, path := range []string{"/applications", "/activity"} {
				b.Run(path[1:], func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						w := httptest.NewRecorder()
						router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
						if w.Code != http.StatusOK {
							b.Fatalf("status=%d body=%s", w.Code, w.Body.String())
						}
					}
				})
			}
		})
	}
}
