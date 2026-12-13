package routes

import (
	"context"
	"net/http"
	"runtime"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	hubApplications "github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/githubactions"
	"github.com/OrcaCD/orca-cd/internal/hub/healthhistory"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/restapi"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	diagnosticsCacheTTL = 3 * time.Second
	demoGoVersion       = "go1.27.0"
)

type AdminDiagnosticsConfig struct {
	TrustedProxiesCount   int
	AllowedIPsCount       int
	SkipAgentVersionCheck bool
	AllowDowngrade        bool
	Version               string
	Commit                string
}

var (
	adminDiagnosticsConfigMu sync.RWMutex
	adminDiagnosticsConfig   AdminDiagnosticsConfig
	diagnosticsStartedAt     = time.Now().UTC()

	diagnosticsCacheMu   sync.Mutex
	diagnosticsCachedAt  time.Time
	diagnosticsCachedVal *adminDiagnosticsResponse
)

func SetAdminDiagnosticsConfig(cfg AdminDiagnosticsConfig) {
	adminDiagnosticsConfigMu.Lock()
	adminDiagnosticsConfig = cfg
	diagnosticsStartedAt = time.Now().UTC()
	adminDiagnosticsConfigMu.Unlock()
	resetDiagnosticsCache()
}

func resetDiagnosticsCache() {
	diagnosticsCacheMu.Lock()
	diagnosticsCachedAt = time.Time{}
	diagnosticsCachedVal = nil
	diagnosticsCacheMu.Unlock()
}

func getAdminDiagnosticsState() (AdminDiagnosticsConfig, time.Time) {
	adminDiagnosticsConfigMu.RLock()
	cfg := adminDiagnosticsConfig
	startedAt := diagnosticsStartedAt
	adminDiagnosticsConfigMu.RUnlock()
	return cfg, startedAt
}

type diagnosticsProcessResponse struct {
	StartedAt      string `json:"startedAt" required:"true" format:"date-time"`
	UptimeSeconds  int64  `json:"uptimeSeconds" required:"true"`
	GoVersion      string `json:"goVersion" required:"true"`
	CPUs           int    `json:"cpus" required:"true"`
	Goroutines     int    `json:"goroutines" required:"true"`
	HeapAllocBytes uint64 `json:"heapAllocBytes" required:"true"`
	SysBytes       uint64 `json:"sysBytes" required:"true"`
}

type diagnosticsQueueResponse struct {
	Queued            int   `json:"queued" required:"true"`
	Capacity          int   `json:"capacity" required:"true"`
	Workers           int   `json:"workers" required:"true"`
	ActiveWorkers     int   `json:"activeWorkers" required:"true"`
	Processed         int64 `json:"processed" required:"true"`
	Dropped           int64 `json:"dropped" required:"true"`
	JobTimeoutSeconds int64 `json:"jobTimeoutSeconds" required:"true"`
}

type diagnosticsConnectionsResponse struct {
	AgentsConnected          int   `json:"agentsConnected" required:"true"`
	AgentsTotal              int   `json:"agentsTotal" required:"true"`
	LogStreams               int   `json:"logStreams" required:"true"`
	StatsStreams             int   `json:"statsStreams" required:"true"`
	MaxStreamsPerAgent       int   `json:"maxStreamsPerAgent" required:"true"`
	BusiestAgentStreams      int   `json:"busiestAgentStreams" required:"true"`
	PendingDeletes           int   `json:"pendingDeletes" required:"true"`
	PendingEnvLists          int   `json:"pendingEnvLists" required:"true"`
	PendingEnvUpdates        int   `json:"pendingEnvUpdates" required:"true"`
	PendingContainerLists    int   `json:"pendingContainerLists" required:"true"`
	PendingContainerInspects int   `json:"pendingContainerInspects" required:"true"`
	DroppedWSMessages        int64 `json:"droppedWsMessages" required:"true"`
	SSEStreams               int   `json:"sseStreams" required:"true"`
	SSEUniqueUsers           int   `json:"sseUniqueUsers" required:"true"`
	SSEBusiestUserStreams    int   `json:"sseBusiestUserStreams" required:"true"`
	SSEMaxPerUser            int   `json:"sseMaxPerUser" required:"true"`
	DroppedSSEEvents         int64 `json:"droppedSseEvents" required:"true"`
}

type diagnosticsPoolResponse struct {
	MaxOpen        int   `json:"maxOpen" required:"true"`
	Open           int   `json:"open" required:"true"`
	InUse          int   `json:"inUse" required:"true"`
	Idle           int   `json:"idle" required:"true"`
	WaitCount      int64 `json:"waitCount" required:"true"`
	WaitDurationMs int64 `json:"waitDurationMs" required:"true"`
}

type diagnosticsTablesResponse struct {
	ApplicationEvents        int64 `json:"applicationEvents" required:"true"`
	AuditLogs                int64 `json:"auditLogs" required:"true"`
	ApplicationHealthChanges int64 `json:"applicationHealthChanges" required:"true"`
	ApplicationDeployments   int64 `json:"applicationDeployments" required:"true"`
	GitHubActionsTriggers    int64 `json:"githubActionsTriggers" required:"true"`
}

type diagnosticsDatabaseResponse struct {
	SizeBytes        int64                     `json:"sizeBytes" required:"true"`
	WALBytes         int64                     `json:"walBytes" required:"true"`
	FreelistPages    int64                     `json:"freelistPages" required:"true"`
	ReclaimableBytes int64                     `json:"reclaimableBytes" required:"true"`
	SchemaVersion    int64                     `json:"schemaVersion" required:"true"`
	SchemaDirty      bool                      `json:"schemaDirty" required:"true"`
	Pool             diagnosticsPoolResponse   `json:"pool" required:"true"`
	Tables           diagnosticsTablesResponse `json:"tables" required:"true"`
}

type diagnosticsPollerResponse struct {
	PollingRepos        int64   `json:"pollingRepos" required:"true"`
	ActiveSyncs         int     `json:"activeSyncs" required:"true"`
	IntervalSeconds     int64   `json:"intervalSeconds" required:"true"`
	LastTickAt          *string `json:"lastTickAt" required:"true" nullable:"true" format:"date-time"`
	RejectedManualSyncs int64   `json:"rejectedManualSyncs" required:"true"`
}

type diagnosticsImagePullDebouncerResponse struct {
	Pending   int   `json:"pending" required:"true"`
	Coalesced int64 `json:"coalesced" required:"true"`
}

type diagnosticsHealthGateResponse struct {
	Verifying              int `json:"verifying" required:"true"`
	WaitingForOfflineAgent int `json:"waitingForOfflineAgent" required:"true"`
}

type diagnosticsWorkersResponse struct {
	Poller             diagnosticsPollerResponse             `json:"poller" required:"true"`
	ImagePullDebouncer diagnosticsImagePullDebouncerResponse `json:"imagePullDebouncer" required:"true"`
	HealthGate         diagnosticsHealthGateResponse         `json:"healthGate" required:"true"`
}

type diagnosticsVacuumResponse struct {
	IntervalSeconds int64   `json:"intervalSeconds" required:"true"`
	StartedAt       *string `json:"startedAt" required:"true" nullable:"true" format:"date-time"`
	LastRunAt       *string `json:"lastRunAt" required:"true" nullable:"true" format:"date-time"`
	LastDurationMs  int64   `json:"lastDurationMs" required:"true"`
	LastError       *string `json:"lastError" required:"true" nullable:"true"`
}

type diagnosticsPrunerResponse struct {
	IntervalSeconds  int64   `json:"intervalSeconds" required:"true"`
	RetentionSeconds int64   `json:"retentionSeconds" required:"true"`
	StartedAt        *string `json:"startedAt" required:"true" nullable:"true" format:"date-time"`
	LastRunAt        *string `json:"lastRunAt" required:"true" nullable:"true" format:"date-time"`
	LastPrunedRows   int64   `json:"lastPrunedRows" required:"true"`
	LastError        *string `json:"lastError" required:"true" nullable:"true"`
}

type diagnosticsMaintenanceResponse struct {
	Vacuum               diagnosticsVacuumResponse `json:"vacuum" required:"true"`
	HealthHistoryPruner  diagnosticsPrunerResponse `json:"healthHistoryPruner" required:"true"`
	GitHubTriggersPruner diagnosticsPrunerResponse `json:"githubTriggersPruner" required:"true"`
}

type diagnosticsConfigResponse struct {
	TrustedProxiesCount   int  `json:"trustedProxiesCount" required:"true"`
	AllowedIPsCount       int  `json:"allowedIpsCount" required:"true"`
	SkipAgentVersionCheck bool `json:"skipAgentVersionCheck" required:"true"`
	AllowDowngrade        bool `json:"allowDowngrade" required:"true"`
	ProxyHeaderDetected   bool `json:"proxyHeaderDetected" required:"true"`
}

type diagnosticsAgentIssue struct {
	Name    string `json:"name" required:"true"`
	Version string `json:"version" required:"true"`
}

type diagnosticsAgentCapabilityIssue struct {
	Name    string   `json:"name" required:"true"`
	Missing []string `json:"missing" required:"true"`
}

type diagnosticsAgentIssuesResponse struct {
	IncompatibleAgents  []diagnosticsAgentIssue           `json:"incompatibleAgents" required:"true"`
	OutdatedAgents      []diagnosticsAgentIssue           `json:"outdatedAgents" required:"true"`
	MissingCapabilities []diagnosticsAgentCapabilityIssue `json:"missingCapabilities" required:"true"`
}

type adminDiagnosticsResponse struct {
	GeneratedAt string                         `json:"generatedAt" required:"true" format:"date-time"`
	Demo        bool                           `json:"demo" required:"true"`
	Version     string                         `json:"version" required:"true"`
	Commit      string                         `json:"commit" required:"true"`
	Process     diagnosticsProcessResponse     `json:"process" required:"true"`
	Queue       diagnosticsQueueResponse       `json:"queue" required:"true"`
	Connections diagnosticsConnectionsResponse `json:"connections" required:"true"`
	Database    diagnosticsDatabaseResponse    `json:"database" required:"true"`
	Workers     diagnosticsWorkersResponse     `json:"workers" required:"true"`
	Maintenance diagnosticsMaintenanceResponse `json:"maintenance" required:"true"`
	Config      diagnosticsConfigResponse      `json:"config" required:"true"`
	AgentIssues diagnosticsAgentIssuesResponse `json:"agentIssues" required:"true"`
}

var AdminDiagnosticsHandler = restapi.Handler(huma.Operation{
	OperationID: "get-diagnostics",
	Method:      http.MethodGet,
	Path:        "/admin/diagnostics",
	Summary:     "Get hub runtime diagnostics",
	Description: "Returns a read-only snapshot of hub runtime, database, queues, connections, workers, and maintenance state. Returns sample data in demo mode. " + requiresAdmin,
	Tags:        []string{tagAdmin},
	Security:    restapi.Authenticated,
	Errors:      []int{http.StatusForbidden},
}, func(ctx context.Context, _ *struct{}) (*struct{ Body adminDiagnosticsResponse }, error) {
	cfg, startedAt := getAdminDiagnosticsState()
	now := time.Now().UTC()

	if DemoMode {
		return &struct{ Body adminDiagnosticsResponse }{Body: demoDiagnosticsSnapshot(cfg, now)}, nil
	}

	snapshot, err := cachedDiagnosticsSnapshot(ctx, cfg, startedAt)
	if err != nil {
		return nil, internalError()
	}
	snapshot.Config.ProxyHeaderDetected = detectUntrustedProxy(restapi.GinContext(ctx), cfg.TrustedProxiesCount)
	return &struct{ Body adminDiagnosticsResponse }{Body: snapshot}, nil
})

func cachedDiagnosticsSnapshot(ctx context.Context, cfg AdminDiagnosticsConfig, startedAt time.Time) (adminDiagnosticsResponse, error) {
	diagnosticsCacheMu.Lock()
	defer diagnosticsCacheMu.Unlock()

	if diagnosticsCachedVal != nil && time.Since(diagnosticsCachedAt) < diagnosticsCacheTTL {
		return *diagnosticsCachedVal, nil
	}

	snapshot, err := collectDiagnosticsSnapshot(ctx, cfg, startedAt, time.Now().UTC())
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}
	diagnosticsCachedVal = &snapshot
	diagnosticsCachedAt = time.Now()
	return snapshot, nil
}

func readRuntimeMemory() (heapAllocBytes, sysBytes uint64) {
	samples := []metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/total:bytes"},
	}
	metrics.Read(samples)
	if samples[0].Value.Kind() == metrics.KindUint64 {
		heapAllocBytes = samples[0].Value.Uint64()
	}
	if samples[1].Value.Kind() == metrics.KindUint64 {
		sysBytes = samples[1].Value.Uint64()
	}
	return heapAllocBytes, sysBytes
}

func detectUntrustedProxy(c *gin.Context, trustedProxiesCount int) bool {
	if c == nil {
		return false
	}
	hasFwd := strings.TrimSpace(c.GetHeader("X-Forwarded-For")) != "" ||
		strings.TrimSpace(c.GetHeader("Forwarded")) != "" ||
		strings.TrimSpace(c.GetHeader("X-Real-IP")) != ""
	if !hasFwd {
		return false
	}
	return trustedProxiesCount == 0 || c.ClientIP() == c.RemoteIP()
}

func collectDiagnosticsSnapshot(ctx context.Context, cfg AdminDiagnosticsConfig, startedAt, now time.Time) (adminDiagnosticsResponse, error) {
	dbStats, err := db.Stats(ctx)
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}

	tables, err := loadTableCounts(ctx)
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}

	pollingRepos, err := gorm.G[models.Repository](db.DB).
		Where("sync_type = ?", models.SyncTypePolling).
		Count(ctx, "*")
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}

	agentsTotal, agentIssues, err := loadAgentDiagnostics(ctx, cfg.Version)
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}

	healthGate, err := loadHealthGateDiagnostics(ctx)
	if err != nil {
		return adminDiagnosticsResponse{}, err
	}

	heapAllocBytes, sysBytes := readRuntimeMemory()

	queueStats := hubApplications.DefaultQueue.Stats()
	pollerStats := hubApplications.DefaultPoller.Stats()
	debouncerStats := hubApplications.DefaultImagePullDebouncer.Stats()
	wsStats := websocket.DefaultHub.Stats()
	sseBrokerStats := sse.DefaultBroker.Stats()
	sseUserStats := sseConnectionStats()
	vacuumStats := db.VacuumStats()
	healthPrunerStats := healthhistory.PrunerStats()
	ghaPrunerStats := githubactions.PrunerStats()

	uptimeSeconds := max(int64(now.Sub(startedAt)/time.Second), 0)

	return adminDiagnosticsResponse{
		GeneratedAt: now.Format(time.RFC3339),
		Demo:        false,
		Version:     cfg.Version,
		Commit:      cfg.Commit,
		Process: diagnosticsProcessResponse{
			StartedAt:      startedAt.UTC().Format(time.RFC3339),
			UptimeSeconds:  uptimeSeconds,
			GoVersion:      runtime.Version(),
			CPUs:           runtime.GOMAXPROCS(0),
			Goroutines:     runtime.NumGoroutine(),
			HeapAllocBytes: heapAllocBytes,
			SysBytes:       sysBytes,
		},
		Queue: diagnosticsQueueResponse{
			Queued:            queueStats.Queued,
			Capacity:          queueStats.Capacity,
			Workers:           queueStats.Workers,
			ActiveWorkers:     queueStats.ActiveWorkers,
			Processed:         queueStats.Processed,
			Dropped:           queueStats.Dropped,
			JobTimeoutSeconds: queueStats.JobTimeoutSeconds,
		},
		Connections: diagnosticsConnectionsResponse{
			AgentsConnected:          wsStats.ConnectedAgents,
			AgentsTotal:              agentsTotal,
			LogStreams:               wsStats.LogStreams,
			StatsStreams:             wsStats.StatsStreams,
			MaxStreamsPerAgent:       wsStats.MaxStreamsPerAgent,
			BusiestAgentStreams:      wsStats.BusiestAgentStreams,
			PendingDeletes:           wsStats.PendingDeletes,
			PendingEnvLists:          wsStats.PendingEnvLists,
			PendingEnvUpdates:        wsStats.PendingEnvUpdates,
			PendingContainerLists:    wsStats.PendingContainerLists,
			PendingContainerInspects: wsStats.PendingContainerInspects,
			DroppedWSMessages:        wsStats.DroppedMessages,
			SSEStreams:               sseBrokerStats.ActiveConnections,
			SSEUniqueUsers:           sseUserStats.UniqueUsers,
			SSEBusiestUserStreams:    sseUserStats.BusiestUser,
			SSEMaxPerUser:            sseUserStats.MaxPerUser,
			DroppedSSEEvents:         sseBrokerStats.DroppedEvents,
		},
		Database: diagnosticsDatabaseResponse{
			SizeBytes:        dbStats.SizeBytes,
			WALBytes:         dbStats.WALBytes,
			FreelistPages:    dbStats.FreelistPages,
			ReclaimableBytes: dbStats.ReclaimableBytes,
			SchemaVersion:    dbStats.SchemaVersion,
			SchemaDirty:      dbStats.SchemaDirty,
			Pool: diagnosticsPoolResponse{
				MaxOpen:        dbStats.Pool.MaxOpen,
				Open:           dbStats.Pool.Open,
				InUse:          dbStats.Pool.InUse,
				Idle:           dbStats.Pool.Idle,
				WaitCount:      dbStats.Pool.WaitCount,
				WaitDurationMs: dbStats.Pool.WaitDurationMs,
			},
			Tables: tables,
		},
		Workers: diagnosticsWorkersResponse{
			Poller: diagnosticsPollerResponse{
				PollingRepos:        pollingRepos,
				ActiveSyncs:         pollerStats.ActiveSyncs,
				IntervalSeconds:     pollerStats.IntervalSeconds,
				LastTickAt:          formatOptionalTime(pollerStats.LastTickAt),
				RejectedManualSyncs: pollerStats.RejectedManualSyncs,
			},
			ImagePullDebouncer: diagnosticsImagePullDebouncerResponse{
				Pending:   debouncerStats.Pending,
				Coalesced: debouncerStats.Coalesced,
			},
			HealthGate: healthGate,
		},
		Maintenance: diagnosticsMaintenanceResponse{
			Vacuum: diagnosticsVacuumResponse{
				IntervalSeconds: vacuumStats.IntervalSeconds,
				StartedAt:       formatOptionalTime(vacuumStats.StartedAt),
				LastRunAt:       formatOptionalTime(vacuumStats.LastRunAt),
				LastDurationMs:  vacuumStats.LastDurationMs,
				LastError:       optionalString(vacuumStats.LastError),
			},
			HealthHistoryPruner: diagnosticsPrunerResponse{
				IntervalSeconds:  healthPrunerStats.IntervalSeconds,
				RetentionSeconds: healthPrunerStats.RetentionSeconds,
				StartedAt:        formatOptionalTime(healthPrunerStats.StartedAt),
				LastRunAt:        formatOptionalTime(healthPrunerStats.LastRunAt),
				LastPrunedRows:   healthPrunerStats.LastPrunedRows,
				LastError:        optionalString(healthPrunerStats.LastError),
			},
			GitHubTriggersPruner: diagnosticsPrunerResponse{
				IntervalSeconds:  ghaPrunerStats.IntervalSeconds,
				RetentionSeconds: ghaPrunerStats.RetentionSeconds,
				StartedAt:        formatOptionalTime(ghaPrunerStats.StartedAt),
				LastRunAt:        formatOptionalTime(ghaPrunerStats.LastRunAt),
				LastPrunedRows:   ghaPrunerStats.LastPrunedRows,
				LastError:        optionalString(ghaPrunerStats.LastError),
			},
		},
		Config: diagnosticsConfigResponse{
			TrustedProxiesCount:   cfg.TrustedProxiesCount,
			AllowedIPsCount:       cfg.AllowedIPsCount,
			SkipAgentVersionCheck: cfg.SkipAgentVersionCheck,
			AllowDowngrade:        cfg.AllowDowngrade,
		},
		AgentIssues: agentIssues,
	}, nil
}

func loadTableCounts(ctx context.Context) (diagnosticsTablesResponse, error) {
	var out diagnosticsTablesResponse
	var err error
	if out.ApplicationEvents, err = gorm.G[models.ApplicationEvent](db.DB).Count(ctx, "*"); err != nil {
		return diagnosticsTablesResponse{}, err
	}
	if out.AuditLogs, err = gorm.G[models.AuditLog](db.DB).Count(ctx, "*"); err != nil {
		return diagnosticsTablesResponse{}, err
	}
	if out.ApplicationHealthChanges, err = gorm.G[models.ApplicationHealthChange](db.DB).Count(ctx, "*"); err != nil {
		return diagnosticsTablesResponse{}, err
	}
	if out.ApplicationDeployments, err = gorm.G[models.ApplicationDeployment](db.DB).Count(ctx, "*"); err != nil {
		return diagnosticsTablesResponse{}, err
	}
	if out.GitHubActionsTriggers, err = gorm.G[models.GitHubActionsTrigger](db.DB).Count(ctx, "*"); err != nil {
		return diagnosticsTablesResponse{}, err
	}
	return out, nil
}

func loadAgentDiagnostics(ctx context.Context, hubVersion string) (int, diagnosticsAgentIssuesResponse, error) {
	issues := diagnosticsAgentIssuesResponse{
		IncompatibleAgents:  []diagnosticsAgentIssue{},
		OutdatedAgents:      []diagnosticsAgentIssue{},
		MissingCapabilities: []diagnosticsAgentCapabilityIssue{},
	}

	agents, err := gorm.G[models.Agent](db.DB).Select("id", "name", "status", "version").Find(ctx)
	if err != nil {
		return 0, issues, err
	}

	names := make(map[string]string, len(agents))
	for i := range agents {
		name := agents[i].Name.String()
		names[agents[i].Id] = name
		if agents[i].Status == models.AgentStatusOffline {
			continue
		}
		switch version.CheckAgentCompatibility(hubVersion, agents[i].Version) {
		case version.AgentIncompatible:
			issues.IncompatibleAgents = append(issues.IncompatibleAgents, diagnosticsAgentIssue{
				Name:    name,
				Version: agents[i].Version,
			})
		case version.AgentOutdated:
			issues.OutdatedAgents = append(issues.OutdatedAgents, diagnosticsAgentIssue{
				Name:    name,
				Version: agents[i].Version,
			})
		}
	}

	for _, id := range websocket.DefaultHub.ConnectedAgentsMissingCapability(websocket.CapabilityContainerMonitoring) {
		name := names[id]
		if name == "" {
			name = id
		}
		issues.MissingCapabilities = append(issues.MissingCapabilities, diagnosticsAgentCapabilityIssue{
			Name:    name,
			Missing: []string{websocket.CapabilityContainerMonitoring},
		})
	}

	slices.SortFunc(issues.IncompatibleAgents, func(a, b diagnosticsAgentIssue) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(issues.OutdatedAgents, func(a, b diagnosticsAgentIssue) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(issues.MissingCapabilities, func(a, b diagnosticsAgentCapabilityIssue) int { return strings.Compare(a.Name, b.Name) })

	return len(agents), issues, nil
}

func loadHealthGateDiagnostics(ctx context.Context) (diagnosticsHealthGateResponse, error) {
	verifying, err := deployments.AllVerifying(ctx)
	if err != nil {
		return diagnosticsHealthGateResponse{}, err
	}
	offline, err := offlineApplications(ctx, verifying)
	if err != nil {
		return diagnosticsHealthGateResponse{}, err
	}
	return diagnosticsHealthGateResponse{
		Verifying:              len(verifying),
		WaitingForOfflineAgent: len(offline),
	}, nil
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func demoDiagnosticsSnapshot(cfg AdminDiagnosticsConfig, now time.Time) adminDiagnosticsResponse {
	started := now.Add(-(2*24*time.Hour + 6*time.Hour))
	lastTick := now.Add(-9 * time.Second)
	fiveHoursAgo := now.Add(-5 * time.Hour)
	thirtyFiveMinsAgo := now.Add(-35 * time.Minute)

	queueDefaults := (*hubApplications.Queue)(nil).Stats()
	pollerDefaults := (*hubApplications.Poller)(nil).Stats()
	wsDefaults := (*websocket.Hub)(nil).Stats()
	vacuumDefaults := db.VacuumStats()
	healthPrunerDefaults := healthhistory.PrunerStats()
	ghaPrunerDefaults := githubactions.PrunerStats()
	schemaVersion, err := db.CurrentSchemaVersion()
	if err != nil {
		schemaVersion = 0
	}

	return adminDiagnosticsResponse{
		GeneratedAt: now.Format(time.RFC3339),
		Demo:        true,
		Version:     cfg.Version,
		Commit:      cfg.Commit,
		Process: diagnosticsProcessResponse{
			StartedAt:      started.Format(time.RFC3339),
			UptimeSeconds:  int64((2*24*time.Hour + 6*time.Hour) / time.Second),
			GoVersion:      demoGoVersion,
			CPUs:           2,
			Goroutines:     94,
			HeapAllocBytes: 54525952,
			SysBytes:       100663296,
		},
		Queue: diagnosticsQueueResponse{
			Queued:            0,
			Capacity:          queueDefaults.Capacity,
			Workers:           queueDefaults.Workers,
			ActiveWorkers:     0,
			Processed:         318,
			Dropped:           0,
			JobTimeoutSeconds: queueDefaults.JobTimeoutSeconds,
		},
		Connections: diagnosticsConnectionsResponse{
			AgentsConnected:          3,
			AgentsTotal:              3,
			LogStreams:               1,
			StatsStreams:             0,
			MaxStreamsPerAgent:       wsDefaults.MaxStreamsPerAgent,
			BusiestAgentStreams:      1,
			PendingDeletes:           0,
			PendingEnvLists:          0,
			PendingEnvUpdates:        0,
			PendingContainerLists:    0,
			PendingContainerInspects: 0,
			DroppedWSMessages:        0,
			SSEStreams:               1,
			SSEUniqueUsers:           1,
			SSEBusiestUserStreams:    1,
			SSEMaxPerUser:            maxSSEConnectionsPerUser,
			DroppedSSEEvents:         0,
		},
		Database: diagnosticsDatabaseResponse{
			SizeBytes:        19293798,
			WALBytes:         786432,
			FreelistPages:    64,
			ReclaimableBytes: 262144,
			SchemaVersion:    int64(schemaVersion),
			SchemaDirty:      false,
			Pool: diagnosticsPoolResponse{
				MaxOpen:        10,
				Open:           3,
				InUse:          1,
				Idle:           2,
				WaitCount:      0,
				WaitDurationMs: 0,
			},
			Tables: diagnosticsTablesResponse{
				ApplicationEvents:        1240,
				AuditLogs:                410,
				ApplicationHealthChanges: 6320,
				ApplicationDeployments:   96,
				GitHubActionsTriggers:    6,
			},
		},
		Workers: diagnosticsWorkersResponse{
			Poller: diagnosticsPollerResponse{
				PollingRepos:        4,
				ActiveSyncs:         0,
				IntervalSeconds:     pollerDefaults.IntervalSeconds,
				LastTickAt:          formatOptionalTime(&lastTick),
				RejectedManualSyncs: 0,
			},
			ImagePullDebouncer: diagnosticsImagePullDebouncerResponse{
				Pending:   0,
				Coalesced: 11,
			},
			HealthGate: diagnosticsHealthGateResponse{
				Verifying:              0,
				WaitingForOfflineAgent: 0,
			},
		},
		Maintenance: diagnosticsMaintenanceResponse{
			Vacuum: diagnosticsVacuumResponse{
				IntervalSeconds: vacuumDefaults.IntervalSeconds,
				StartedAt:       formatOptionalTime(&started),
				LastRunAt:       formatOptionalTime(&fiveHoursAgo),
				LastDurationMs:  420,
				LastError:       nil,
			},
			HealthHistoryPruner: diagnosticsPrunerResponse{
				IntervalSeconds:  healthPrunerDefaults.IntervalSeconds,
				RetentionSeconds: healthPrunerDefaults.RetentionSeconds,
				StartedAt:        formatOptionalTime(&started),
				LastRunAt:        formatOptionalTime(&fiveHoursAgo),
				LastPrunedRows:   210,
				LastError:        nil,
			},
			GitHubTriggersPruner: diagnosticsPrunerResponse{
				IntervalSeconds:  ghaPrunerDefaults.IntervalSeconds,
				RetentionSeconds: ghaPrunerDefaults.RetentionSeconds,
				StartedAt:        formatOptionalTime(&started),
				LastRunAt:        formatOptionalTime(&thirtyFiveMinsAgo),
				LastPrunedRows:   8,
				LastError:        nil,
			},
		},
		Config: diagnosticsConfigResponse{
			TrustedProxiesCount:   0,
			AllowedIPsCount:       0,
			SkipAgentVersionCheck: false,
			AllowDowngrade:        false,
			ProxyHeaderDetected:   false,
		},
		AgentIssues: diagnosticsAgentIssuesResponse{
			IncompatibleAgents:  []diagnosticsAgentIssue{},
			OutdatedAgents:      []diagnosticsAgentIssue{},
			MissingCapabilities: []diagnosticsAgentCapabilityIssue{},
		},
	}
}
