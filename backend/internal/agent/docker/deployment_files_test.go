package docker

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func newDeploymentFilesDir(t *testing.T) (string, *os.Root) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "application")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return dir, root
}

func TestDeploymentFilesMovesPreviewManifestOnUpdate(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	const name = "app.conf"
	if err := root.WriteFile(name, []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(filepath.Dir(dir), ".orcacd-managed-files")
	if err := os.Mkdir(legacyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDir, "application.json")
	if err := os.WriteFile(legacyPath, []byte(`{"paths":["app.conf"],"revision":"previous"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	update := prepareFiles(t, dir, root, map[string][]byte{name: []byte("updated")})
	if err := update.apply(); err != nil {
		t.Fatal(err)
	}
	if err := update.finish(); err != nil {
		t.Fatal(err)
	}
	requireDeploymentFile(t, root, name, "updated")
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), ".orcacd", "managed-files", "application.json")); err != nil {
		t.Fatalf("new manifest: %v", err)
	}
	if _, err := os.Stat(legacyPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("preview manifest survived the update: %v", err)
	}
}

func TestRestoreDeselectedDeploymentFileMode(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	const name = "private.conf"
	if err := root.WriteFile(name, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := deploymentFilesManifest{Paths: []string{name}, Revision: "old"}
	if err := storeDeploymentFilesManifest(dir, manifest); err != nil {
		t.Fatal(err)
	}
	update, err := prepareDeploymentFiles(root, dir, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := update.apply(); err != nil {
		t.Fatal(err)
	}
	if err := update.restore(); err != nil {
		t.Fatal(err)
	}
	asset, err := readDeploymentAsset(root, name, 100)
	if err != nil || !asset.exists || string(asset.content) != "previous" || asset.mode != 0o600 {
		t.Fatalf("restored file = %q, exists = %t, mode = %o, error = %v", asset.content, asset.exists, asset.mode, err)
	}
}

func prepareFiles(t *testing.T, dir string, root *os.Root, files map[string][]byte) *deploymentFilesUpdate {
	t.Helper()
	manifest, err := loadDeploymentFilesManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	update, err := prepareDeploymentFiles(root, dir, manifest, files)
	if err != nil {
		t.Fatal(err)
	}
	return update
}

func requireDeploymentFile(t *testing.T, root *os.Root, name, content string) {
	t.Helper()
	got, err := root.ReadFile(name)
	if err != nil || string(got) != content {
		t.Fatalf("%s = %q, error %v, want %q", name, got, err, content)
	}
}

func TestDeploymentFilesSwitchFileAndDirectory(t *testing.T) {
	for _, tt := range []struct {
		name, oldPath, newPath string
	}{
		{"file to directory", "config", "config/sub/app.conf"},
		{"directory to file", "config/sub/app.conf", "config"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, root := newDeploymentFilesDir(t)
			old := prepareFiles(t, dir, root, map[string][]byte{tt.oldPath: []byte("old")})
			if err := old.apply(); err != nil {
				t.Fatal(err)
			}
			if err := old.finish(); err != nil {
				t.Fatal(err)
			}

			newFiles := map[string][]byte{tt.newPath: []byte("new")}
			update := prepareFiles(t, dir, root, newFiles)
			if err := update.apply(); err != nil {
				t.Fatal(err)
			}
			requireDeploymentFile(t, root, tt.newPath, "new")
			if runtime.GOOS != "windows" && tt.oldPath == "config" {
				info, err := root.Stat("config/sub")
				if err != nil || info.Mode().Perm() != 0o755 {
					t.Fatalf("managed directory is not accessible to non-root services: %v, %v", info, err)
				}
			}
			if err := update.restore(); err != nil {
				t.Fatal(err)
			}
			requireDeploymentFile(t, root, tt.oldPath, "old")
			restored, err := loadDeploymentFilesManifest(dir)
			if err != nil || restored.Revision != old.current.Revision || !slices.Equal(restored.Paths, []string{tt.oldPath}) {
				t.Fatalf("restored manifest = %+v, error %v", restored, err)
			}

			// Retry an interrupted update with both paths in the pending manifest.
			update = prepareFiles(t, dir, root, newFiles)
			if err := update.apply(); err != nil {
				t.Fatal(err)
			}
			retry := prepareFiles(t, dir, root, newFiles)
			if err := retry.apply(); err != nil {
				t.Fatal(err)
			}
			if err := retry.finish(); err != nil {
				t.Fatal(err)
			}
			requireDeploymentFile(t, root, tt.newPath, "new")
			finished, err := loadDeploymentFilesManifest(dir)
			if err != nil || !slices.Equal(finished.Paths, []string{tt.newPath}) {
				t.Fatalf("finished manifest = %+v, error %v", finished, err)
			}

			deselected := prepareFiles(t, dir, root, nil)
			if err := deselected.apply(); err != nil {
				t.Fatal(err)
			}
			if err := deselected.finish(); err != nil {
				t.Fatal(err)
			}
			if _, err := root.Lstat("config"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("deselection left a deployment path: %v", err)
			}
		})
	}
}

func TestDeploymentFilesProtectUnmanagedDirectoryContents(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	old := prepareFiles(t, dir, root, map[string][]byte{"config/sub/app.conf": []byte("old")})
	if err := old.apply(); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("config/local.conf", []byte("local"), 0o600); err != nil {
		t.Fatal(err)
	}

	update := prepareFiles(t, dir, root, map[string][]byte{"config": []byte("new")})
	if err := update.apply(); err == nil {
		t.Fatal("expected a nonempty unmanaged directory to prevent replacement")
	}
	if err := update.restore(); err != nil {
		t.Fatal(err)
	}
	requireDeploymentFile(t, root, "config/local.conf", "local")
	requireDeploymentFile(t, root, "config/sub/app.conf", "old")
}

func TestDeploymentFilesAdoptAndRestoreEmptyPlaceholders(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	if err := root.Mkdir("nginx.conf", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("app.env", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	update := prepareFiles(t, dir, root, map[string][]byte{
		"nginx.conf": []byte("nginx"),
		"app.env":    []byte("APP=git"),
	})
	if err := update.apply(); err != nil {
		t.Fatal(err)
	}
	requireDeploymentFile(t, root, "nginx.conf", "nginx")
	requireDeploymentFile(t, root, "app.env", "APP=git")
	if err := update.restore(); err != nil {
		t.Fatal(err)
	}
	requireDeploymentFile(t, root, "app.env", "")
	info, err := root.Stat("nginx.conf")
	if err != nil || !info.IsDir() {
		t.Fatalf("restored bind placeholder: %v, %v", info, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o750 {
		t.Fatalf("restored bind placeholder permissions = %o", info.Mode().Perm())
	}
}

func TestDeploymentFilesProtectPlaceholderEditedBeforeApply(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	const name = "app.env"
	if err := root.WriteFile(name, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	update := prepareFiles(t, dir, root, map[string][]byte{name: []byte("APP=git")})
	if err := root.WriteFile(name, []byte("APP=local"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := update.apply(); err == nil {
		t.Fatal("expected an updated placeholder to prevent adoption")
	}
	if err := update.restore(); err != nil {
		t.Fatal(err)
	}
	requireDeploymentFile(t, root, name, "APP=local")
}

func TestDeploymentFilesCleanUpLegacyOverrideAlias(t *testing.T) {
	dir, root := newDeploymentFilesDir(t)
	const name = "compose.override.yml"
	if err := root.WriteFile(name, []byte("services: {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := storeDeploymentFilesManifest(dir, deploymentFilesManifest{Paths: []string{name}, Revision: "old"}); err != nil {
		t.Fatal(err)
	}
	update := prepareFiles(t, dir, root, nil)
	if err := update.apply(); err != nil {
		t.Fatal(err)
	}
	if err := update.finish(); err != nil {
		t.Fatal(err)
	}
	if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("formerly managed override remains on disk: %v", err)
	}
}
