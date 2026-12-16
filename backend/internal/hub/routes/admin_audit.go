package routes

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/restapi"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

const defaultAuditLogLimit = 20

const auditLogSearchCondition = "event_type LIKE @search OR target_type LIKE @search OR target_id LIKE @search" +
	" OR user_id IN (SELECT id FROM users WHERE name LIKE @search OR email LIKE @search)" +
	" OR api_token_id IN (SELECT id FROM api_tokens WHERE name LIKE @search)" +
	" OR (target_type = 'repository' AND target_id IN (SELECT id FROM repositories WHERE name LIKE @search))" +
	" OR (target_type = 'user' AND target_id IN (SELECT id FROM users WHERE name LIKE @search))" +
	" OR (target_type = 'oidc-provider' AND target_id IN (SELECT id FROM oidc_providers WHERE name LIKE @search))" +
	" OR (target_type = 'role' AND target_id IN (SELECT id FROM roles WHERE name LIKE @search))" +
	" OR (target_type = 'api-token' AND target_id IN (SELECT id FROM api_tokens WHERE name LIKE @search))" +
	" OR (target_type = 'passkey' AND target_id IN (SELECT id FROM passkeys WHERE name LIKE @search))"

type auditLogResponse struct {
	Id        string `json:"id" required:"true"`
	CreatedAt string `json:"createdAt" required:"true" format:"date-time"`
	EventType string `json:"eventType" required:"true" example:"created"`
	// Huma can't mark objects as nullable, so the field is documented as optional.
	User          *adminUserResponse  `json:"user" doc:"Who made the change. null for system events and deleted users."`
	TargetType    string              `json:"targetType" required:"true" example:"agent"`
	TargetId      *string             `json:"targetId" required:"true" nullable:"true"`
	TargetName    *string             `json:"targetName" required:"true" nullable:"true" doc:"Display name of the target resource, if available."`
	TargetIcon    *string             `json:"targetIcon" required:"true" nullable:"true" doc:"Icon name for applications and agents, or provider key for repositories."`
	TargetBuiltIn *models.RoleBuiltIn `json:"targetBuiltIn" required:"true" nullable:"true" enum:"admin,user" doc:"Built-in role key for built-in role targets, null otherwise."`
	TargetDeleted bool                `json:"targetDeleted" required:"true" doc:"Whether the target resource no longer exists."`
	// APITokenId is set when the action was made with an API token.
	APITokenId   *string `json:"apiTokenId" required:"true" nullable:"true" doc:"The API token the change was made with. null for changes in the web UI."`
	APITokenName *string `json:"apiTokenName" required:"true" nullable:"true" doc:"Display name of the API token, if it still exists."`
}

type auditLogsResponse struct {
	Items   []auditLogResponse `json:"items" required:"true"`
	HasMore bool               `json:"hasMore" required:"true" doc:"Whether there are older entries after these"`
}

// The paging parameters are strings because invalid values fall back to the
// default instead of being rejected.
type listAuditLogsInput struct {
	Limit  string `query:"limit" default:"20" doc:"The number of entries to return"`
	Offset string `query:"offset" default:"0" doc:"The number of entries to skip"`
	Search string `query:"search" doc:"Only returns entries whose event, target or user contains the text"`
}

type auditTargetKey struct {
	targetType string
	targetId   string
}

type resolvedAuditTarget struct {
	name    string
	icon    string
	builtIn *models.RoleBuiltIn
}

var AdminListAuditLogsHandler = restapi.Handler(huma.Operation{
	OperationID: "list-audit-logs",
	Method:      http.MethodGet,
	Path:        "/admin/audit-logs",
	Summary:     "List audit log entries",
	Description: "Lists the audit log, newest first. " + requiresAdmin,
	Tags:        []string{tagAdmin},
	Security:    restapi.Authenticated,
	Errors:      []int{http.StatusForbidden},
}, func(ctx context.Context, input *listAuditLogsInput) (*struct{ Body auditLogsResponse }, error) {
	limit := defaultAuditLogLimit
	if l := input.Limit; l != "" {
		if v, err := strconv.Atoi(l); err == nil && v > 0 {
			limit = v
		}
	}

	offset := 0
	if o := input.Offset; o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			offset = v
		}
	}

	query := gorm.G[models.AuditLog](db.DB).Order("created_at DESC")
	if search := strings.TrimSpace(input.Search); search != "" {
		condition, args, err := buildAuditLogSearchCondition(ctx, search)
		if err != nil {
			return nil, huma.Error500InternalServerError("Failed to fetch audit logs")
		}
		query = query.Where(condition, args...)
	}

	query = query.
		Offset(offset).
		Limit(limit+1).
		Preload("User", func(db gorm.PreloadBuilder) error {
			return nil
		})

	auditLogs, err := query.Find(ctx)
	if err != nil {
		return nil, huma.Error500InternalServerError("Failed to fetch audit logs")
	}

	hasMore := false
	if len(auditLogs) > limit {
		hasMore = true
		auditLogs = auditLogs[:limit]
	}

	resolvedTargets, queriedTypes, apiTokenNames := resolveAuditLogTargets(ctx, auditLogs)

	responses := make([]auditLogResponse, len(auditLogs))
	for i, log := range auditLogs {
		var userResp *adminUserResponse
		if log.User != nil {
			u := toAdminUserResponse(log.User, nil, nil)
			userResp = &u
		}

		var targetName *string
		var targetIcon *string
		var targetBuiltIn *models.RoleBuiltIn
		var targetDeleted bool

		if log.TargetId != nil && *log.TargetId != "" {
			if resolved, ok := resolvedTargets[auditTargetKey{log.TargetType, *log.TargetId}]; ok {
				if resolved.name != "" {
					targetName = new(resolved.name)
				}
				if resolved.icon != "" {
					targetIcon = new(resolved.icon)
				}
				if resolved.builtIn != nil {
					targetBuiltIn = resolved.builtIn
				}
			} else {
				if queriedTypes[log.TargetType] {
					targetDeleted = true
				}
				if log.TargetName != nil && log.TargetName.String() != "" {
					targetName = new(log.TargetName.String())
				}
			}
		} else if log.TargetName != nil && log.TargetName.String() != "" {
			targetName = new(log.TargetName.String())
		}

		var apiTokenName *string
		if log.APITokenId != nil && *log.APITokenId != "" {
			if name, ok := apiTokenNames[*log.APITokenId]; ok && name != "" {
				apiTokenName = new(name)
			}
		}

		responses[i] = auditLogResponse{
			Id:            log.Id,
			CreatedAt:     log.CreatedAt.Format(time.RFC3339),
			EventType:     log.EventType,
			User:          userResp,
			TargetType:    log.TargetType,
			TargetId:      log.TargetId,
			TargetName:    targetName,
			TargetIcon:    targetIcon,
			TargetBuiltIn: targetBuiltIn,
			TargetDeleted: targetDeleted,
			APITokenId:    log.APITokenId,
			APITokenName:  apiTokenName,
		}
	}

	return &struct{ Body auditLogsResponse }{Body: auditLogsResponse{Items: responses, HasMore: hasMore}}, nil
})

func buildAuditLogSearchCondition(ctx context.Context, search string) (string, []any, error) {
	clauses := []string{auditLogSearchCondition}
	args := []any{sql.Named("search", "%"+search+"%")}

	lowerSearch := strings.ToLower(search)

	apps, err := gorm.G[models.Application](db.DB).Select("id", "name").Find(ctx)
	if err != nil {
		return "", nil, err
	}
	var appIDs []string
	for i := range apps {
		if strings.Contains(strings.ToLower(apps[i].Name.String()), lowerSearch) {
			appIDs = append(appIDs, apps[i].Id)
		}
	}
	if len(appIDs) > 0 {
		clauses = append(clauses, "(target_type = 'application' AND target_id IN @appIds)")
		args = append(args, sql.Named("appIds", appIDs))
	}

	agents, err := gorm.G[models.Agent](db.DB).Select("id", "name").Find(ctx)
	if err != nil {
		return "", nil, err
	}
	var agentIDs []string
	for i := range agents {
		if strings.Contains(strings.ToLower(agents[i].Name.String()), lowerSearch) {
			agentIDs = append(agentIDs, agents[i].Id)
		}
	}
	if len(agentIDs) > 0 {
		clauses = append(clauses, "(target_type = 'agent' AND target_id IN @agentIds)")
		args = append(args, sql.Named("agentIds", agentIDs))
	}

	return "(" + strings.Join(clauses, " OR ") + ")", args, nil
}

func resolveAuditLogTargets(
	ctx context.Context,
	logs []models.AuditLog,
) (map[auditTargetKey]resolvedAuditTarget, map[string]bool, map[string]string) {
	resolved := make(map[auditTargetKey]resolvedAuditTarget)
	queried := make(map[string]bool)
	apiTokenNames := make(map[string]string)

	idsByType := make(map[string]map[string]struct{})
	addID := func(targetType, id string) {
		if id == "" {
			return
		}
		if idsByType[targetType] == nil {
			idsByType[targetType] = make(map[string]struct{})
		}
		idsByType[targetType][id] = struct{}{}
	}

	apiTokenIDs := make(map[string]struct{})
	for _, log := range logs {
		if log.TargetId != nil && *log.TargetId != "" {
			addID(log.TargetType, *log.TargetId)
			if log.TargetType == "api-token" {
				apiTokenIDs[*log.TargetId] = struct{}{}
			}
		}
		if log.APITokenId != nil && *log.APITokenId != "" {
			apiTokenIDs[*log.APITokenId] = struct{}{}
		}
	}

	if ids := mapKeys(idsByType["application"]); len(ids) > 0 {
		apps, err := gorm.G[models.Application](db.DB).Select("id", "name", "icon").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve application targets for audit logs")
		} else {
			queried["application"] = true
			for i := range apps {
				resolved[auditTargetKey{"application", apps[i].Id}] = resolvedAuditTarget{
					name: apps[i].Name.String(),
					icon: apps[i].Icon,
				}
			}
		}
	}

	if ids := mapKeys(idsByType["agent"]); len(ids) > 0 {
		agents, err := gorm.G[models.Agent](db.DB).Select("id", "name", "icon").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve agent targets for audit logs")
		} else {
			queried["agent"] = true
			for i := range agents {
				resolved[auditTargetKey{"agent", agents[i].Id}] = resolvedAuditTarget{
					name: agents[i].Name.String(),
					icon: agents[i].Icon,
				}
			}
		}
	}

	if ids := mapKeys(idsByType["repository"]); len(ids) > 0 {
		repos, err := gorm.G[models.Repository](db.DB).Select("id", "name", "provider").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve repository targets for audit logs")
		} else {
			queried["repository"] = true
			for i := range repos {
				resolved[auditTargetKey{"repository", repos[i].Id}] = resolvedAuditTarget{
					name: repos[i].Name,
					icon: string(repos[i].Provider),
				}
			}
		}
	}

	if ids := mapKeys(idsByType["user"]); len(ids) > 0 {
		users, err := gorm.G[models.User](db.DB).Select("id", "name").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve user targets for audit logs")
		} else {
			queried["user"] = true
			for i := range users {
				resolved[auditTargetKey{"user", users[i].Id}] = resolvedAuditTarget{
					name: users[i].Name,
				}
			}
		}
	}

	if ids := mapKeys(idsByType["oidc-provider"]); len(ids) > 0 {
		providers, err := gorm.G[models.OIDCProvider](db.DB).Select("id", "name").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve OIDC provider targets for audit logs")
		} else {
			queried["oidc-provider"] = true
			for i := range providers {
				resolved[auditTargetKey{"oidc-provider", providers[i].Id}] = resolvedAuditTarget{
					name: providers[i].Name,
				}
			}
		}
	}

	if ids := mapKeys(idsByType["role"]); len(ids) > 0 {
		roles, err := gorm.G[models.Role](db.DB).Select("id", "name", "built_in").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve role targets for audit logs")
		} else {
			queried["role"] = true
			for i := range roles {
				resolved[auditTargetKey{"role", roles[i].Id}] = resolvedAuditTarget{
					name:    roles[i].Name,
					builtIn: roles[i].BuiltIn,
				}
			}
		}
	}

	if ids := mapKeys(apiTokenIDs); len(ids) > 0 {
		tokens, err := gorm.G[models.APIToken](db.DB).Select("id", "name").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve API tokens for audit logs")
		} else {
			if len(idsByType["api-token"]) > 0 {
				queried["api-token"] = true
			}
			for i := range tokens {
				apiTokenNames[tokens[i].Id] = tokens[i].Name
				resolved[auditTargetKey{"api-token", tokens[i].Id}] = resolvedAuditTarget{
					name: tokens[i].Name,
				}
			}
		}
	}

	if ids := mapKeys(idsByType["passkey"]); len(ids) > 0 {
		passkeys, err := gorm.G[models.Passkey](db.DB).Select("id", "name").Where("id IN ?", ids).Find(ctx)
		if err != nil {
			utils.Log.Warn().Err(err).Msg("Failed to resolve passkey targets for audit logs")
		} else {
			queried["passkey"] = true
			for i := range passkeys {
				resolved[auditTargetKey{"passkey", passkeys[i].Id}] = resolvedAuditTarget{
					name: passkeys[i].Name,
				}
			}
		}
	}

	return resolved, queried, apiTokenNames
}

func mapKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
