package docker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/OrcaCD/orca-cd/internal/shared/deployfiles"
	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/google/uuid"
)

const (
	deploymentFilesLabel             = "orca-cd.deployment-files"
	maxManifestBytes                 = 256 << 10
	deploymentFilesMetadataDir       = ".orcacd/managed-files"
	legacyDeploymentFilesMetadataDir = ".orcacd-managed-files"
)

type deploymentFilesManifest struct {
	Paths    []string `json:"paths"`
	Revision string   `json:"revision"`
}

type deploymentAsset struct {
	content []byte
	mode    fs.FileMode
	exists  bool
	// Empty placeholders can be adopted or removed only while they are empty.
	requireEmpty bool
}

type deploymentAssetChange struct {
	name              string
	previous, current deploymentAsset
}

type deploymentFilesUpdate struct {
	root            *os.Root
	dir             string
	previous        deploymentFilesManifest
	current         deploymentFilesManifest
	removals        []deploymentAssetChange
	writes          []deploymentAssetChange
	pruneDirs       []string
	applied         []deploymentAssetChange
	manifestChanged bool
}

func openDeploymentFiles(dir string) (*os.Root, deploymentFilesManifest, error) {
	base, err := os.OpenRoot(filepath.Dir(dir))
	if err != nil {
		return nil, deploymentFilesManifest{}, err
	}
	defer func() { _ = base.Close() }()
	root, err := openDeploymentAssetDir(base, filepath.Base(dir))
	if err != nil {
		return nil, deploymentFilesManifest{}, err
	}
	manifest, err := loadDeploymentFilesManifest(dir)
	if err != nil {
		_ = root.Close()
		return nil, deploymentFilesManifest{}, err
	}
	return root, manifest, nil
}

func loadDeploymentFilesManifest(dir string) (deploymentFilesManifest, error) {
	var manifest deploymentFilesManifest
	root, err := os.OpenRoot(filepath.Dir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return manifest, nil
	}
	if err != nil {
		return manifest, err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(dir) + ".json"
	asset, err := readDeploymentAsset(root, path.Join(deploymentFilesMetadataDir, name), maxManifestBytes)
	if err == nil && !asset.exists {
		asset, err = readDeploymentAsset(root, path.Join(legacyDeploymentFilesMetadataDir, name), maxManifestBytes)
	}
	if err != nil || !asset.exists {
		return manifest, err
	}
	if err := json.Unmarshal(asset.content, &manifest); err != nil {
		return manifest, fmt.Errorf("invalid managed file manifest: %w", err)
	}
	for _, name := range manifest.Paths {
		if err := deployfiles.ValidateTrackedPath(name); err != nil {
			return manifest, fmt.Errorf("invalid managed file manifest: %w", err)
		}
	}
	return manifest, nil
}

func prepareDeploymentFiles(root *os.Root, dir string, previous deploymentFilesManifest, files map[string][]byte) (*deploymentFilesUpdate, error) {
	paths := slices.Sorted(maps.Keys(files))
	if err := deployfiles.ValidatePaths(paths); err != nil {
		return nil, err
	}
	size := 0
	for _, name := range paths {
		size += len(files[name])
		if size > deployfiles.MaxBytes {
			return nil, fmt.Errorf("additional files exceed %d bytes at %q", deployfiles.MaxBytes, name)
		}
	}
	oldPaths := make(map[string]bool, len(previous.Paths))
	allPaths := make(map[string]bool, len(previous.Paths)+len(files))
	newDirs := make(map[string]bool)
	for _, name := range previous.Paths {
		oldPaths[name], allPaths[name] = true, true
	}
	for _, name := range paths {
		allPaths[name] = true
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			newDirs[dir] = true
		}
	}

	update := &deploymentFilesUpdate{root: root, dir: dir, previous: previous, current: previous}
	managedFiles := make(map[string]bool)
	pruneDirs := make(map[string]bool)
	oldSize := 0
	for _, name := range slices.Sorted(maps.Keys(allPaths)) {
		// A managed file can be replaced by a directory. It shadows its
		// descendants until removal, including paths from an interrupted sync.
		var old deploymentAsset
		shadowed := hasManagedFileAncestor(name, managedFiles)
		if !shadowed {
			var err error
			old, err = readDeploymentAsset(root, name, 2*deployfiles.MaxBytes-oldSize)
			if err != nil {
				return nil, fmt.Errorf("read deployment file %q: %w", name, err)
			}
			oldSize += len(old.content)
			if oldPaths[name] && old.exists && old.mode.IsRegular() {
				managedFiles[name] = true
			}
		}

		content, selected := files[name]
		if !selected {
			if old.exists && old.mode.IsRegular() {
				update.removals = append(update.removals, deploymentAssetChange{name: name, previous: old})
			}
			if !shadowed {
				for dir := path.Dir(name); dir != "." && !newDirs[dir]; dir = path.Dir(dir) {
					if _, replacing := files[dir]; !replacing {
						pruneDirs[dir] = true
					}
				}
			}
			continue
		}

		mode := fs.FileMode(0o644)
		if old.exists && old.mode.IsRegular() {
			if !oldPaths[name] {
				if len(old.content) != 0 {
					return nil, fmt.Errorf("deployment file %q already exists and is not managed by Git sync", name)
				}
				old.requireEmpty = true
			}
			if oldPaths[name] && bytes.Equal(content, old.content) {
				continue
			}
			mode = old.mode.Perm()
		}
		update.writes = append(update.writes, deploymentAssetChange{
			name: name, previous: old, current: deploymentAsset{content: content, mode: mode, exists: true},
		})
	}
	update.pruneDirs = slices.Sorted(maps.Keys(pruneDirs))
	slices.Reverse(update.pruneDirs)
	if len(update.removals)+len(update.writes) != 0 || !slices.Equal(paths, previous.Paths) {
		update.current = deploymentFilesManifest{Paths: paths}
		if len(paths) != 0 {
			update.current.Revision = uuid.NewString()
		}
	}
	return update, nil
}

func hasManagedFileAncestor(name string, managedFiles map[string]bool) bool {
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if managedFiles[dir] {
			return true
		}
	}
	return false
}

func (u *deploymentFilesUpdate) apply() error {
	if len(u.removals)+len(u.writes) == 0 && slices.Equal(u.previous.Paths, u.current.Paths) {
		return nil
	}
	// Record ownership of new paths before installing them. If the agent stops
	// before finishing, a retry can still track both new and deselected files.
	pending := u.current
	pending.Paths = slices.Clone(pending.Paths)
	for _, name := range u.previous.Paths {
		if _, found := slices.BinarySearch(u.current.Paths, name); !found {
			pending.Paths = append(pending.Paths, name)
		}
	}
	if err := storeDeploymentFilesManifest(u.dir, pending); err != nil {
		return err
	}
	u.manifestChanged = true
	for _, change := range u.removals {
		if err := u.applyFileChange(change); err != nil {
			return fmt.Errorf("remove deployment file %q: %w", change.name, err)
		}
	}
	for _, name := range u.pruneDirs {
		if err := u.removeDirectory(name, false); err != nil {
			return fmt.Errorf("prune deployment directory %q: %w", name, err)
		}
	}
	for _, change := range u.writes {
		if change.previous.mode.IsDir() {
			if err := u.removeDirectory(change.name, true); err != nil {
				return fmt.Errorf("replace deployment directory %q: %w", change.name, err)
			}
			change.previous = deploymentAsset{}
		}
		if err := u.applyFileChange(change); err != nil {
			return fmt.Errorf("apply deployment file %q: %w", change.name, err)
		}
	}
	return nil
}

func (u *deploymentFilesUpdate) applyFileChange(change deploymentAssetChange) error {
	var recordDirectory func(string)
	if change.current.exists {
		recordDirectory = u.recordCreatedDirectory
	}
	parent, err := openDeploymentAssetParent(u.root, change.name, 0o755, recordDirectory)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	if err := setDeploymentAsset(parent, filepath.Base(change.name), change.previous, change.current); err != nil {
		return err
	}
	u.applied = append(u.applied, change)
	return nil
}

func (u *deploymentFilesUpdate) removeDirectory(name string, required bool) error {
	parent, err := openDeploymentAssetParent(u.root, name, 0, nil)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	defer func() { _ = parent.Close() }()
	base := filepath.Base(name)
	info, err := parent.Lstat(base)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		if required {
			return errors.New("path is no longer a directory")
		}
		return nil
	}
	change := deploymentAssetChange{name: name, previous: deploymentAsset{mode: info.Mode(), exists: true}}
	if err := setDeploymentAsset(parent, base, change.previous, change.current); err != nil {
		if !required && (errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist)) {
			return nil
		}
		return err
	}
	u.applied = append(u.applied, change)
	return nil
}

func (u *deploymentFilesUpdate) recordCreatedDirectory(name string) {
	u.applied = append(u.applied, deploymentAssetChange{
		name: name, current: deploymentAsset{mode: fs.ModeDir, exists: true},
	})
}

func (u *deploymentFilesUpdate) recordCreatedEnvFile(name string) {
	u.applied = append(u.applied, deploymentAssetChange{
		name: name, current: deploymentAsset{exists: true, requireEmpty: true},
	})
}

func (u *deploymentFilesUpdate) finish() error {
	if !u.manifestChanged {
		return nil
	}
	for _, name := range u.previous.Paths {
		if _, found := slices.BinarySearch(u.current.Paths, name); !found {
			return storeDeploymentFilesManifest(u.dir, u.current)
		}
	}
	return nil
}

func (u *deploymentFilesUpdate) restore() error {
	var err error
	for _, change := range slices.Backward(u.applied) {
		parent, restoreErr := openDeploymentAssetParent(u.root, change.name, 0, nil)
		if restoreErr == nil {
			restoreErr = setDeploymentAsset(parent, filepath.Base(change.name), change.current, change.previous)
			_ = parent.Close()
		}
		if restoreErr != nil && (change.previous.exists || !errors.Is(restoreErr, fs.ErrNotExist)) {
			err = errors.Join(err, fmt.Errorf("restore deployment path %q: %w", change.name, restoreErr))
		}
	}
	if u.manifestChanged && err == nil {
		err = storeDeploymentFilesManifest(u.dir, u.previous)
	}
	return err
}

func storeDeploymentFilesManifest(dir string, manifest deploymentFilesManifest) error {
	root, err := os.OpenRoot(filepath.Dir(dir))
	if len(manifest.Paths) == 0 && errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(dir) + ".json"
	currentPath := path.Join(deploymentFilesMetadataDir, name)
	legacyPath := path.Join(legacyDeploymentFilesMetadataDir, name)
	if len(manifest.Paths) == 0 {
		// Remove the preview manifest first so a retry can't fall back to it.
		if err := removeDeploymentFilesManifest(root, legacyPath); err != nil {
			return err
		}
		return removeDeploymentFilesManifest(root, currentPath)
	}

	data, err := json.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("encode managed file manifest: %w", err)
	}
	if len(data) > maxManifestBytes {
		return errors.New("managed file manifest is too large")
	}
	parent, err := openDeploymentAssetParent(root, currentPath, 0o700, func(string) {})
	if err != nil {
		return fmt.Errorf("open managed file metadata directory: %w", err)
	}
	defer func() { _ = parent.Close() }()
	if err := writeRootFileAtomic(parent, name, data); err != nil {
		return fmt.Errorf("write managed file manifest: %w", err)
	}
	return removeDeploymentFilesManifest(root, legacyPath)
}

func removeDeploymentFilesManifest(root *os.Root, name string) error {
	parent, err := openDeploymentAssetParent(root, name, 0, nil)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	if err := parent.Remove(filepath.Base(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove managed file manifest: %w", err)
	}
	return nil
}

func readDeploymentAsset(root *os.Root, name string, limit int) (deploymentAsset, error) {
	parent, err := openDeploymentAssetParent(root, name, 0, nil)
	if errors.Is(err, fs.ErrNotExist) {
		return deploymentAsset{}, nil
	}
	if err != nil {
		return deploymentAsset{}, err
	}
	defer func() { _ = parent.Close() }()
	base := filepath.Base(name)
	info, err := parent.Lstat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return deploymentAsset{}, nil
	}
	if err != nil {
		return deploymentAsset{}, err
	}
	asset := deploymentAsset{mode: info.Mode(), exists: true}
	if info.IsDir() {
		return asset, nil
	}
	if !info.Mode().IsRegular() {
		return deploymentAsset{}, errors.New("not a regular file")
	}
	file, err := parent.Open(base)
	if err != nil {
		return deploymentAsset{}, err
	}
	defer func() { _ = file.Close() }()
	actual, err := file.Stat()
	if err != nil {
		return deploymentAsset{}, err
	}
	if !os.SameFile(info, actual) {
		return deploymentAsset{}, errors.New("file changed while opening it")
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if len(data) > limit {
		return deploymentAsset{}, errors.New("managed files exceed the size limit")
	}
	asset.content = data
	return asset, err
}

func setDeploymentAsset(parent *os.Root, name string, previous, current deploymentAsset) error {
	info, err := parent.Lstat(name)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	if !missing && (!previous.exists || info.Mode().Type() != previous.mode.Type()) {
		return errors.New("path changed since it was checked")
	}
	if !missing && previous.requireEmpty && info.Size() != 0 {
		return errors.New("placeholder is no longer empty")
	}
	if !current.exists {
		if !missing {
			return parent.Remove(name)
		}
		return nil
	}
	if current.mode.IsDir() {
		if err := parent.Mkdir(name, current.mode.Perm()); err != nil {
			return err
		}
		dir, err := openDeploymentAssetDir(parent, name)
		if err != nil {
			return err
		}
		defer func() { _ = dir.Close() }()
		return dir.Chmod(".", current.mode.Perm())
	}
	return writeRootFileAtomicWithMode(parent, name, current.content, current.mode.Perm())
}

// Check and pin each parent directory so symlinks cannot redirect a write
// into another directory, even when their target is inside the deployment.
func openDeploymentAssetParent(root *os.Root, name string, mode fs.FileMode, recordDirectory func(string)) (*os.Root, error) {
	parent, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	dirs, _, nested := strings.CutLast(name, "/")
	if !nested {
		return parent, nil
	}
	var relative string
	for dir := range strings.SplitSeq(dirs, "/") {
		relative = path.Join(relative, dir)
		child, err := openDeploymentAssetDir(parent, dir)
		if recordDirectory != nil && errors.Is(err, fs.ErrNotExist) {
			if mkdirErr := parent.Mkdir(dir, mode); mkdirErr == nil {
				recordDirectory(relative)
			} else if !errors.Is(mkdirErr, fs.ErrExist) {
				_ = parent.Close()
				return nil, mkdirErr
			}
			child, err = openDeploymentAssetDir(parent, dir)
		}
		_ = parent.Close()
		if err != nil {
			return nil, err
		}
		parent = child
	}
	return parent, nil
}

func openDeploymentAssetDir(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", name)
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := child.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		_ = child.Close()
		return nil, fmt.Errorf("directory %q changed while opening it", name)
	}
	return child, nil
}

func applyDeploymentFilesLabel(project *composetypes.Project, revision string) {
	for name, service := range project.Services {
		if revision == "" {
			delete(service.Labels, deploymentFilesLabel)
		} else {
			service.Labels[deploymentFilesLabel] = revision
		}
		project.Services[name] = service
	}
}
