package applications

import (
	"fmt"
	"os"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// BenchmarkBackgroundWork uses the Hub's migrations, SQLite settings and SQL
// logger. The Git provider returns a fixed commit without a network round trip.
func BenchmarkBackgroundWork(b *testing.B) {
	for _, sizeKiB := range []int{0, 256} {
		b.Run(fmt.Sprintf("%dKiB", sizeKiB), func(b *testing.B) {
			b.Chdir(b.TempDir())
			if err := os.Mkdir("data", 0o750); err != nil {
				b.Fatal(err)
			}
			log := zerolog.Nop()
			if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
				b.Fatal(err)
			}
			if err := db.Connect(log, zerolog.InfoLevel, false); err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { _ = db.Close() })
			repo, agent := seedRepo(b), seedAgent(b)
			repo.Provider = testSyncProvider
			repositories.Register(testSyncProvider, &mockProvider{latestCommit: repositories.CommitInfo{Hash: "abc123"}})
			q := setupSyncQueue(b)
			ctx := b.Context()
			var app models.Application
			for i := range 16 {
				name := fmt.Sprintf("app-%d", i)
				app = models.Application{
					Name: crypto.EncryptedString(name), NameHash: crypto.BlindIndex(name),
					RepositoryId: repo.Id, AgentId: agent.Id, Branch: "main", Commit: "abc123",
					Path: "compose.yaml", ComposeFile: "services: {}", ImagePollEnabled: true,
				}
				if sizeKiB > 0 {
					app.AdditionalFilePaths = []string{"config"}
					files, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config": make([]byte, sizeKiB<<10)})
					if err != nil {
						b.Fatal(err)
					}
					app.AdditionalFiles = files
				}
				if err := gorm.G[models.Application](db.DB).Create(ctx, &app); err != nil {
					b.Fatal(err)
				}
			}

			b.Run("unchangedPoll", func(b *testing.B) {
				origin := SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling}
				for b.Loop() {
					SyncRepository(ctx, &repo, origin, &log)
					for len(q.jobs) > 0 {
						processSyncJob(ctx, <-q.jobs, &log)
					}
				}
			})
			b.Run("agentSettings", func(b *testing.B) {
				previous := websocket.DefaultHub
				h := websocket.NewHub(&log)
				websocket.DefaultHub = h
				b.Cleanup(func() { websocket.DefaultHub = previous; h.Shutdown() })
				client, err := h.Register(agent.Id, nil)
				if err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					websocket.SendAgentSettings(ctx, agent.Id, &log)
					if len(client.Send) != 1 || len((<-client.Send).GetAgentSettings().GetImagePollSettings()) != 16 {
						b.Fatal("missing agent settings")
					}
				}
			})
			b.Run("nameHashCheck", func(b *testing.B) {
				for b.Loop() {
					if err := db.BackfillNameHashes(ctx, db.DB); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("fileWrite", func(b *testing.B) {
				for b.Loop() {
					if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).Update(ctx, "additional_files", app.AdditionalFiles); err != nil {
						b.Fatal(err)
					}
				}
			})
		})
	}
}
