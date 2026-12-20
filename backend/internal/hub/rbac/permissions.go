// Package rbac resolves what a user is allowed to do from the roles assigned to them.
package rbac

import (
	"context"
	"errors"
	"math/bits"
	"slices"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const permissionsContextKey = "rbac_permissions"

var ErrMissingUser = errors.New("rbac: no authenticated user in context")

type actionMask uint16

const numResources = 5

const (
	actionBitRead actionMask = 1 << iota
	actionBitCreate
	actionBitUpdate
	actionBitDelete
	actionBitDeploy
	actionBitPullImages
	actionBitRollback
	actionBitSync
	actionBitInspect
	actionBitUpgrade
)

var validActions [numResources]actionMask

func init() {
	for _, resource := range models.PermissionResources {
		if _, ok := resourceIndex(resource); !ok {
			panic("rbac: unmapped permission resource: " + string(resource))
		}
	}
	for resource, actions := range models.PermissionActions {
		ri, ok := resourceIndex(resource)
		if !ok {
			panic("rbac: unknown permission resource: " + string(resource))
		}
		for _, action := range actions {
			bit := actionBit(action)
			if bit == 0 {
				panic("rbac: unknown permission action: " + string(action))
			}
			validActions[ri] |= bit
		}
	}
}

func resourceIndex(resource models.PermissionResource) (int, bool) {
	switch resource {
	case models.ResourceApplication:
		return 0, true
	case models.ResourceRepository:
		return 1, true
	case models.ResourceAgent:
		return 2, true
	case models.ResourceNotification:
		return 3, true
	case models.ResourceAPIToken:
		return 4, true
	default:
		return 0, false
	}
}

func actionBit(action models.PermissionAction) actionMask {
	switch action {
	case models.ActionRead:
		return actionBitRead
	case models.ActionCreate:
		return actionBitCreate
	case models.ActionUpdate:
		return actionBitUpdate
	case models.ActionDelete:
		return actionBitDelete
	case models.ActionDeploy:
		return actionBitDeploy
	case models.ActionPullImages:
		return actionBitPullImages
	case models.ActionRollback:
		return actionBitRollback
	case models.ActionSync:
		return actionBitSync
	case models.ActionInspect:
		return actionBitInspect
	case models.ActionUpgrade:
		return actionBitUpgrade
	default:
		return 0
	}
}

// Permissions is the union of all grants of a user's roles.
type Permissions struct {
	admin  bool
	global [numResources]actionMask
	scoped [numResources]map[string]actionMask
	roles  []AssignedRole
}

// Admin returns permissions that allow everything.
func Admin() *Permissions {
	return &Permissions{admin: true}
}

// New builds the permissions for a set of grants. Every action implies read
// access on the same resources, since nothing can be changed without seeing it.
func New(grants []models.RolePermission) *Permissions {
	p := &Permissions{}
	for i := range grants {
		g := &grants[i]
		ri, ok := resourceIndex(g.Resource)
		if !ok {
			continue
		}
		bit := actionBit(g.Action)
		if validActions[ri]&bit == 0 {
			continue
		}
		if g.ResourceId == nil {
			p.global[ri] |= bit | actionBitRead
			continue
		}
		// Creating is not tied to an existing resource.
		if g.Action == models.ActionCreate {
			continue
		}
		p.addScoped(ri, *g.ResourceId, bit)
	}
	return p
}

func (p *Permissions) addScoped(ri int, id string, bit actionMask) {
	byID := p.scoped[ri]
	if byID == nil {
		byID = make(map[string]actionMask)
		p.scoped[ri] = byID
	}
	byID[id] |= bit | actionBitRead
}

func (p *Permissions) IsAdmin() bool {
	return p != nil && p.admin
}

// CanAll reports whether the action is allowed on every resource of the type.
func (p *Permissions) CanAll(resource models.PermissionResource, action models.PermissionAction) bool {
	if p == nil {
		return false
	}
	if p.admin {
		return true
	}
	ri, ok := resourceIndex(resource)
	if !ok {
		return false
	}
	return p.global[ri]&actionBit(action) != 0
}

// Can reports whether the action is allowed on the resource with the given ID.
// An empty ID only matches grants on all resources of the type.
func (p *Permissions) Can(resource models.PermissionResource, action models.PermissionAction, id string) bool {
	if p.CanAll(resource, action) {
		return true
	}
	if p == nil || id == "" {
		return false
	}
	ri, ok := resourceIndex(resource)
	if !ok {
		return false
	}
	return p.scoped[ri][id]&actionBit(action) != 0
}

// CanAny reports whether the action is allowed on at least one resource of the type.
func (p *Permissions) CanAny(resource models.PermissionResource, action models.PermissionAction) bool {
	if p.CanAll(resource, action) {
		return true
	}
	if p == nil {
		return false
	}
	ri, ok := resourceIndex(resource)
	if !ok {
		return false
	}
	bit := actionBit(action)
	if bit == 0 {
		return false
	}
	for _, mask := range p.scoped[ri] {
		if mask&bit != 0 {
			return true
		}
	}
	return false
}

// IDs returns the resources the action is allowed on. all is true when it is
// allowed on every resource of the type, ids is then nil.
func (p *Permissions) IDs(resource models.PermissionResource, action models.PermissionAction) (ids []string, all bool) {
	if p.CanAll(resource, action) {
		return nil, true
	}
	ids = []string{}
	if p == nil {
		return ids, false
	}
	ri, ok := resourceIndex(resource)
	if !ok {
		return ids, false
	}
	bit := actionBit(action)
	if bit == 0 {
		return ids, false
	}
	byID := p.scoped[ri]
	if len(byID) == 0 {
		return ids, false
	}
	ids = make([]string, 0, len(byID))
	for id, mask := range byID {
		if mask&bit != 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, false
}

// Restrict limits the permissions to the scopes of an API token, so a token
// never gets more than its owner. A token of an admin only gets admin access
// with the admin scope. Like role grants, every scope implies read access.
func (p *Permissions) Restrict(scopes []models.APITokenScope) *Permissions {
	if p.IsAdmin() && slices.Contains(scopes, models.APITokenScopeAdmin) {
		restricted := Admin()
		restricted.roles = p.Roles()
		return restricted
	}

	restricted := &Permissions{roles: p.Roles()}
	if p == nil {
		return restricted
	}
	for _, scope := range scopes {
		resource, action, ok := scope.Permission()
		if !ok {
			continue
		}
		ri, ok := resourceIndex(resource)
		if !ok {
			continue
		}
		bit := actionBit(action)
		if validActions[ri]&bit == 0 {
			continue
		}
		if p.admin || p.global[ri]&bit != 0 {
			restricted.global[ri] |= bit | actionBitRead
			continue
		}
		if action == models.ActionCreate {
			continue
		}
		for id, mask := range p.scoped[ri] {
			if mask&bit != 0 {
				restricted.addScoped(ri, id, bit)
			}
		}
	}
	return restricted
}

// ResourceGrant lists the actions allowed on all resources of a type and on single resources.
type ResourceGrant struct {
	All       []models.PermissionAction            `json:"all"`
	Resources map[string][]models.PermissionAction `json:"resources"`
}

// Grants returns the effective permissions per resource type, so clients can
// hide what the user is not allowed to do.
func (p *Permissions) Grants() map[models.PermissionResource]ResourceGrant {
	grants := make(map[models.PermissionResource]ResourceGrant, len(models.PermissionResources))
	for _, resource := range models.PermissionResources {
		validList := models.PermissionActions[resource]
		grant := ResourceGrant{
			All:       []models.PermissionAction{},
			Resources: map[string][]models.PermissionAction{},
		}
		ri, ok := resourceIndex(resource)
		if !ok {
			grants[resource] = grant
			continue
		}
		var allMask actionMask
		if p != nil {
			if p.admin {
				allMask = validActions[ri]
			} else {
				allMask = p.global[ri]
			}
		}
		if allMask != 0 {
			grant.All = make([]models.PermissionAction, 0, bits.OnesCount16(uint16(allMask&validActions[ri])))
			for _, action := range validList {
				if allMask&actionBit(action) != 0 {
					grant.All = append(grant.All, action)
				}
			}
		}
		if p != nil && !p.admin {
			for id, mask := range p.scoped[ri] {
				extra := (mask &^ allMask) & validActions[ri]
				if extra == 0 {
					continue
				}
				actions := make([]models.PermissionAction, 0, bits.OnesCount16(uint16(extra)))
				for _, action := range validList {
					if extra&actionBit(action) != 0 {
						actions = append(actions, action)
					}
				}
				grant.Resources[id] = actions
			}
		}
		grants[resource] = grant
	}
	return grants
}

// AssignedRole is a role of a user. Sources tells whether an admin assigned it,
// it comes from an OIDC group, or both.
type AssignedRole struct {
	Id      string
	Name    string
	BuiltIn *models.RoleBuiltIn
	Sources []models.UserRoleSource
}

// Roles returns the roles the permissions were loaded from.
func (p *Permissions) Roles() []AssignedRole {
	if p == nil {
		return nil
	}
	return p.roles
}

type grantRow struct {
	RoleId     string
	RoleName   string
	BuiltIn    *models.RoleBuiltIn
	Source     models.UserRoleSource
	Resource   *models.PermissionResource
	Action     *models.PermissionAction
	ResourceId *string
}

// Load resolves the permissions of a user from their roles. It runs on every
// authenticated request, so roles and grants are loaded with a single query.
func Load(ctx context.Context, tx *gorm.DB, userID string) (*Permissions, error) {
	rows, err := gorm.G[grantRow](tx).Raw(`
		SELECT roles.id AS role_id, roles.name AS role_name, roles.built_in, user_roles.source,
			role_permissions.resource, role_permissions.action, role_permissions.resource_id
		FROM user_roles
		JOIN roles ON roles.id = user_roles.role_id
		LEFT JOIN role_permissions ON role_permissions.role_id = roles.id
		WHERE user_roles.user_id = ?`, userID).Find(ctx)
	if err != nil {
		return nil, err
	}

	var (
		roles   []AssignedRole
		indexOf = make(map[string]int)
		grants  = make([]models.RolePermission, 0, len(rows))
		admin   bool
	)
	for i := range rows {
		row := &rows[i]
		idx, ok := indexOf[row.RoleId]
		if !ok {
			idx = len(roles)
			indexOf[row.RoleId] = idx
			roles = append(roles, AssignedRole{Id: row.RoleId, Name: row.RoleName, BuiltIn: row.BuiltIn})
		}
		// A role has at most one assignment per source
		if !slices.Contains(roles[idx].Sources, row.Source) {
			roles[idx].Sources = append(roles[idx].Sources, row.Source)
		}
		if row.BuiltIn != nil && *row.BuiltIn == models.RoleBuiltInAdmin {
			admin = true
		}
		if row.Resource != nil && row.Action != nil {
			grants = append(grants, models.RolePermission{Resource: *row.Resource, Action: *row.Action, ResourceId: row.ResourceId})
		}
	}
	for i := range roles {
		slices.Sort(roles[i].Sources)
	}

	p := Admin()
	if !admin {
		p = New(grants)
	}
	p.roles = roles
	return p, nil
}

// Set stores the permissions for the current request.
func Set(c *gin.Context, p *Permissions) {
	c.Set(permissionsContextKey, p)
}

// For returns the permissions of the authenticated user, loading them once per request.
func For(c *gin.Context) (*Permissions, error) {
	if val, ok := c.Get(permissionsContextKey); ok {
		if p, ok := val.(*Permissions); ok {
			return p, nil
		}
	}

	user, ok := auth.GetUser(c)
	if !ok {
		return nil, ErrMissingUser
	}

	p, err := Load(c.Request.Context(), db.DB, user.Id)
	if err != nil {
		return nil, err
	}
	Set(c, p)
	return p, nil
}
