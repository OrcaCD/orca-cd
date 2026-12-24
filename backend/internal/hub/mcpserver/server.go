// Package mcpserver serves the Model Context Protocol endpoint of the hub, so
// AI agents can read the state of applications and deploy them. It runs behind
// the same authentication as the REST API: the permissions of the user, limited
// by the scopes of their API token, decide which tools are listed and which
// applications they can see.
package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var Log = logger.New("mcp")

// errInternal hides database errors from the client, they are logged instead.
var errInternal = errors.New("internal server error")

// toolTimeout bounds a tool call. The SDK doesn't pass on the deadline or
// cancellation of the request, so TimeoutMiddleware doesn't apply to tools.
// It is below the 30s of the middleware, so the answer is written before the
// server's write timeout.
const toolTimeout = 25 * time.Second

// maxRequestBytes limits a request. The largest ones change environment
// variables.
const maxRequestBytes = 64 << 10

// schemaCache keeps the tool schemas, which would otherwise be built by
// reflection for every request, as each request gets its own server.
var schemaCache = mcp.NewSchemaCache()

const instructions = `OrcaCD deploys Docker Compose applications from Git repositories to agents running on Docker hosts.

- An application is a compose file at a path and branch of a repository, deployed by one agent.
- syncStatus tells whether the application runs the compose file of its commit ("synced"), differs from it ("out_of_sync"), is being deployed ("syncing") or is unknown.
- healthStatus is the health of its containers: "healthy", "degraded", "unhealthy", "stopped" or "unknown".
- When a deploy fails, get_application returns the error and the recent events of the application.
- When an application is unhealthy, list_containers shows which container fails and why, get_container_logs what it logged and get_application_health since when it fails.
- Changes to an application belong in its Git repository, OrcaCD deploys what is committed there. Only the env files are kept on the agent: change them with preview_env_update and update_env. list_repositories shows whether the last sync of a repository failed.

To deploy an application, call preview_deploy first and show the user the diff, the changed files and the warnings. Only call deploy_application with its previewId once the user agreed. The deploy is refused when the application changed since the preview.

When a new deployment is broken, list_deployments shows the earlier ones and rollback_application deploys one of them again. Fix the problem in Git afterwards, then deploy or call resume_auto_sync.`

type callerKey struct{}

// caller is who calls the tools. Tools check the permissions themselves, as
// the endpoint can't know which application a call is about.
type caller struct {
	user  *models.User
	perms *rbac.Permissions
	// request is the request the tools run in, for the security log. The
	// stateless server answers within the request, so it outlives the calls.
	request *gin.Context

	// The SDK asks for the server more than once per request.
	serverOnce sync.Once
	server     *mcp.Server
}

// Handler serves MCP over streamable HTTP. It must run after
// middleware.RequireAuth.
func Handler() gin.HandlerFunc {
	handler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		c, ok := r.Context().Value(callerKey{}).(*caller)
		if !ok {
			return nil
		}
		c.serverOnce.Do(func() { c.server = newServer(c) })
		return c.server
	}, &mcp.StreamableHTTPOptions{
		// Every request carries its token, so no session is kept between them.
		Stateless:    true,
		JSONResponse: true,
		// The protection rejects requests to a localhost address with another
		// Host header, which is what a reverse proxy in front of the hub sends.
		// Requests need an API token or pass ValidateOrigin, which a DNS
		// rebinding page can't do.
		DisableLocalhostProtection: true,
		MaxRequestBodyBytes:        maxRequestBytes,
	})

	return func(c *gin.Context) {
		// The stateless server has no stream to open with GET and no session to
		// end with DELETE. Clients expect a 405 for both.
		if c.Request.Method != http.MethodPost {
			c.Header("Allow", http.MethodPost)
			c.JSON(http.StatusMethodNotAllowed, gin.H{"error": "method not allowed"})
			return
		}

		// The SDK runs every call of a JSON-RPC batch at once, so one request could
		// start thousands of them. Batches were dropped from MCP in 2025-06-18.
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes))
		if err != nil {
			if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body too large"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read request body"})
			return
		}
		if bytes.HasPrefix(bytes.TrimLeft(body, " \t\r\n"), []byte("[")) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "batch requests are not supported"})
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))

		user, ok := auth.GetUser(c)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing authentication"})
			return
		}
		perms, err := rbac.For(c)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			return
		}

		ctx := context.WithValue(c.Request.Context(), callerKey{}, &caller{user: user, perms: perms, request: c})
		handler.ServeHTTP(c.Writer, c.Request.WithContext(ctx))
	}
}

// newServer builds a server with the tools the caller is allowed to use, so
// clients don't offer tools that always fail.
func newServer(c *caller) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "orcacd",
		Title:   "OrcaCD",
		Version: version.Version,
	}, &mcp.ServerOptions{Instructions: instructions, SchemaCache: schemaCache})

	if c.perms.CanAny(models.ResourceApplication, models.ActionRead) {
		mcp.AddTool(server, listApplicationsTool, guardTool(c.listApplications))
		mcp.AddTool(server, getApplicationTool, guardTool(c.getApplication))
		mcp.AddTool(server, listApplicationEventsTool, guardTool(c.listApplicationEvents))
		mcp.AddTool(server, getApplicationHealthTool, guardTool(c.getApplicationHealth))
		mcp.AddTool(server, listDeploymentsTool, guardTool(c.listDeployments))
		mcp.AddTool(server, listImageUpdatesTool, guardTool(c.listImageUpdates))
		mcp.AddTool(server, listEnvTool, remoteTool(c, c.listEnv))
		mcp.AddTool(server, listContainersTool, remoteTool(c, c.listContainers))
		mcp.AddTool(server, getContainerStatsTool, remoteTool(c, c.getContainerStats))
	}
	if c.perms.CanAny(models.ResourceApplication, models.ActionPullImages) {
		mcp.AddTool(server, pullImagesTool, guardTool(c.pullImages))
	}
	if c.perms.CanAny(models.ResourceApplication, models.ActionInspect) {
		mcp.AddTool(server, getContainerLogsTool, remoteTool(c, c.getContainerLogs))
		mcp.AddTool(server, inspectContainerTool, remoteTool(c, c.inspectContainer))
	}
	if c.perms.CanAny(models.ResourceAgent, models.ActionRead) {
		mcp.AddTool(server, listAgentsTool, guardTool(c.listAgents))
	}
	if c.perms.CanAny(models.ResourceAgent, models.ActionInspect) {
		mcp.AddTool(server, getAgentLogsTool, remoteTool(c, c.getAgentLogs))
	}
	if c.perms.CanAny(models.ResourceApplication, models.ActionDeploy) {
		mcp.AddTool(server, previewDeployTool, guardTool(c.previewDeploy))
		mcp.AddTool(server, deployApplicationTool, guardTool(c.deployApplication))
		mcp.AddTool(server, runServiceActionTool, remoteTool(c, c.runServiceAction))
		mcp.AddTool(server, getOperationTool, remoteTool(c, c.getOperation))
	}
	if c.perms.CanAny(models.ResourceApplication, models.ActionUpdate) && c.perms.CanAny(models.ResourceApplication, models.ActionDeploy) {
		mcp.AddTool(server, previewEnvUpdateTool, remoteTool(c, c.previewEnvUpdate))
		mcp.AddTool(server, updateEnvTool, remoteTool(c, c.updateEnv))
	}
	if c.perms.CanAny(models.ResourceApplication, models.ActionRollback) {
		mcp.AddTool(server, rollbackApplicationTool, guardTool(c.rollbackApplication))
		mcp.AddTool(server, resumeAutoSyncTool, guardTool(c.resumeAutoSync))
	}
	if c.perms.CanAny(models.ResourceRepository, models.ActionRead) {
		mcp.AddTool(server, listRepositoriesTool, guardTool(c.listRepositories))
		mcp.AddTool(server, listRepositoryBranchesTool, remoteTool(c, c.listRepositoryBranches))
		mcp.AddTool(server, listRepositoryFilesTool, remoteTool(c, c.listRepositoryFiles))
	}
	if c.perms.CanAny(models.ResourceRepository, models.ActionSync) && c.perms.CanAny(models.ResourceApplication, models.ActionDeploy) {
		mcp.AddTool(server, syncRepositoryTool, guardTool(c.syncRepository))
	}
	if c.perms.CanAny(models.ResourceNotification, models.ActionRead) {
		mcp.AddTool(server, listNotificationsTool, guardTool(c.listNotifications))
	}
	if c.perms.CanAny(models.ResourceNotification, models.ActionUpdate) {
		mcp.AddTool(server, previewNotificationTemplateTool, guardTool(c.previewNotificationTemplate))
		mcp.AddTool(server, testNotificationTool, guardTool(c.testNotification))
		mcp.AddTool(server, updateNotificationTemplatesTool, guardTool(c.updateNotificationTemplates))
	}
	return server
}

// guardTool bounds a tool call by toolTimeout and turns a panic into an
// internal error. The SDK runs tools on goroutines of its own without
// recovering, where Gin's Recovery doesn't reach, so a panic would stop the hub.
func guardTool[In, Out any](handler mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (result *mcp.CallToolResult, out Out, err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				tool := ""
				if req != nil && req.Params != nil {
					tool = req.Params.Name
				}
				Log.Error().Str("tool", tool).Str("panic", fmt.Sprint(recovered)).Bytes("stack", debug.Stack()).Msg("tool panicked")
				var zero Out
				result, out, err = nil, zero, errInternal
			}
		}()

		ctx, cancel := context.WithTimeout(ctx, toolTimeout)
		defer cancel()
		return handler(ctx, req, in)
	}
}
