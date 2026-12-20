package rbac

import (
	"fmt"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
)

func benchmarkGrants(scopedCount int) []models.RolePermission {
	grants := make([]models.RolePermission, 0, 4+scopedCount*3)
	grants = append(grants,
		models.RolePermission{Resource: models.ResourceRepository, Action: models.ActionRead},
		models.RolePermission{Resource: models.ResourceAgent, Action: models.ActionRead},
	)
	for i := range scopedCount {
		id := fmt.Sprintf("app-%04d", i)
		grants = append(grants,
			models.RolePermission{Resource: models.ResourceApplication, Action: models.ActionRead, ResourceId: &id},
			models.RolePermission{Resource: models.ResourceApplication, Action: models.ActionDeploy, ResourceId: &id},
			models.RolePermission{Resource: models.ResourceApplication, Action: models.ActionInspect, ResourceId: &id},
		)
	}
	return grants
}

func BenchmarkNew(b *testing.B) {
	for _, scoped := range []int{0, 10, 50, 200} {
		grants := benchmarkGrants(scoped)
		b.Run(fmt.Sprintf("scoped=%d", scoped), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = New(grants)
			}
		})
	}
}

func BenchmarkPermissionsCan(b *testing.B) {
	perms := New(benchmarkGrants(50))
	b.ReportAllocs()
	for b.Loop() {
		_ = perms.Can(models.ResourceApplication, models.ActionDeploy, "app-0025")
		_ = perms.Can(models.ResourceApplication, models.ActionDelete, "app-0025")
	}
}

func BenchmarkPermissionsIDs(b *testing.B) {
	perms := New(benchmarkGrants(50))
	b.ReportAllocs()
	for b.Loop() {
		_, _ = perms.IDs(models.ResourceApplication, models.ActionRead)
	}
}

func BenchmarkPermissionsRestrict(b *testing.B) {
	perms := New(benchmarkGrants(50))
	scopes := []models.APITokenScope{
		models.NewAPITokenScope(models.ResourceApplication, models.ActionRead),
		models.NewAPITokenScope(models.ResourceApplication, models.ActionDeploy),
		models.NewAPITokenScope(models.ResourceRepository, models.ActionRead),
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = perms.Restrict(scopes)
	}
}

func BenchmarkPermissionsGrants(b *testing.B) {
	perms := New(benchmarkGrants(50))
	b.ReportAllocs()
	for b.Loop() {
		_ = perms.Grants()
	}
}
