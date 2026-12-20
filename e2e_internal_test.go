package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetupEndToEnd(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".testrc")
	runOriginGit("commit", "-m", "Add .testrc")

	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	got, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	require.Equal(t, "hello\n", string(got))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	require.Empty(t, stdout.String())
}

func TestSetupPreservesUntrackedFiles(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".config/timber/config.toml", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))

	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Equal(t, " M .config/timber/config.toml\n", stdout.String())

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestSetupResumesAfterFetchFailure(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".config/timber/config.toml", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))

	unavailable := origin + ".unavailable"
	require.NoError(t, os.Rename(origin, unavailable))
	require.Error(t, app.run(t.Context(), []string{"setup"}))

	require.NoError(t, os.Rename(unavailable, origin))
	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Equal(t, " M .config/timber/config.toml\n", stdout.String())

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestSetupResumesWithDifferentRepo(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	require.Error(t, app.run(t.Context(), []string{"setup", "-r", "tester/wrong"}))
	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"config", "--get", "remote.origin.url"}))
	assert.Equal(t, "git@github.com:tester/dotfiles.git\n", stdout.String())
}

func TestSetupResumesAfterWrongBranch(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	require.Error(t, app.run(t.Context(), []string{"setup", "-b", "nonexistent"}))
	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Empty(t, stdout.String())
}

func TestSetupIsIdempotent(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".config/timber/config.toml", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))

	require.NoError(t, app.run(t.Context(), []string{"setup"}))
	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Equal(t, " M .config/timber/config.toml\n", stdout.String())

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestSetupPreservesUntrackedFilesFromSubdir(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".bashrc"), []byte("remote bashrc\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".testrc"), []byte("hello\n"), 0o644))
	runOriginGit("add", ".config/timber/config.toml", ".bashrc", ".testrc")
	runOriginGit("commit", "-m", "Initial commit")

	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(app.home, ".bashrc"), []byte("local bashrc\n"), 0o644))

	subdir := filepath.Join(app.home, "worktrees", "roam")
	require.NoError(t, os.MkdirAll(subdir, 0o755))
	t.Chdir(subdir)

	require.NoError(t, app.run(t.Context(), []string{"setup"}))
	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	gotTestrc, err := os.ReadFile(filepath.Join(app.home, ".testrc"))
	require.NoError(t, err)
	assert.Equal(t, "hello\n", string(gotTestrc))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	gotBashrc, err := os.ReadFile(filepath.Join(app.home, ".bashrc"))
	require.NoError(t, err)
	assert.Equal(t, "local bashrc\n", string(gotBashrc))

	t.Chdir(app.home)
	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Equal(t, " M .bashrc\n M .config/timber/config.toml\n", stdout.String())

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestSyncPreservesUntrackedFilesFromSubdir(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".bashrc"), []byte("base\n"), 0o644))
	runOriginGit("add", ".bashrc")
	runOriginGit("commit", "-m", "Initial commit")

	require.NoError(t, app.run(t.Context(), []string{"setup"}))
	require.NoError(t, app.run(t.Context(), []string{"config", "diff.relative", "true"}))

	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	runOriginGit("add", ".config/timber/config.toml")
	runOriginGit("commit", "-m", "Add timber config")

	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))

	subdir := filepath.Join(app.home, "worktrees", "roam")
	require.NoError(t, os.MkdirAll(subdir, 0o755))
	t.Chdir(subdir)

	require.NoError(t, app.run(t.Context(), []string{"sync"}))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	t.Chdir(app.home)
	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Equal(t, " M .config/timber/config.toml\n", stdout.String())

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestSyncPreservesUntrackedFiles(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".bashrc"), []byte("base\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".oldrc"), []byte("old\n"), 0o644))
	runOriginGit("add", ".bashrc", ".oldrc")
	runOriginGit("commit", "-m", "Initial commit")

	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	// Upstream adds a nested file and renames an existing file.
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	runOriginGit("mv", ".oldrc", ".newrc")
	runOriginGit("add", ".config/timber/config.toml")
	runOriginGit("commit", "-m", "Add timber config and rename .oldrc")

	// Local home has untracked files at both incoming paths plus a dirty tracked file.
	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(app.home, ".newrc"), []byte("local new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(app.home, ".bashrc"), []byte("base\nlocal edit\n"), 0o644))

	require.NoError(t, app.run(t.Context(), []string{"sync"}))

	gotTimber, err := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, err)
	assert.Equal(t, "local = true\n", string(gotTimber))

	gotNewrc, err := os.ReadFile(filepath.Join(app.home, ".newrc"))
	require.NoError(t, err)
	assert.Equal(t, "local new\n", string(gotNewrc))

	gotBashrc, err := os.ReadFile(filepath.Join(app.home, ".bashrc"))
	require.NoError(t, err)
	assert.Equal(t, "base\nlocal edit\n", string(gotBashrc))

	var stdout bytes.Buffer
	app.stdout = &stdout
	require.NoError(t, app.run(t.Context(), []string{"status", "--short"}))
	assert.Contains(t, stdout.String(), " M .config/timber/config.toml\n")
	assert.Contains(t, stdout.String(), " M .newrc\n")
	assert.Contains(t, stdout.String(), " M .bashrc\n")

	matches, err := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, err)
	assert.Empty(t, matches)
}

func TestUpdateRestoresUntrackedOnRebaseFailure(t *testing.T) {
	app, origin, runOriginGit := newEndToEndFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".bashrc"), []byte("base\n"), 0o644))
	runOriginGit("add", ".bashrc")
	runOriginGit("commit", "-m", "Initial commit")

	require.NoError(t, app.run(t.Context(), []string{"setup"}))

	// Create a local commit modifying .bashrc.
	require.NoError(t, os.WriteFile(filepath.Join(app.home, ".bashrc"), []byte("local commit\n"), 0o644))
	require.NoError(t, app.run(t.Context(), []string{"add", ".bashrc"}))
	require.NoError(t, app.run(t.Context(), []string{"commit", "-m", "Local edit"}))

	// Upstream modifies .bashrc incompatibly AND adds .config/timber/config.toml.
	require.NoError(t, os.WriteFile(filepath.Join(origin, ".bashrc"), []byte("upstream conflict\n"), 0o644))
	timberDir := filepath.Join(origin, ".config", "timber")
	require.NoError(t, os.MkdirAll(timberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(timberDir, "config.toml"), []byte("remote = true\n"), 0o644))
	runOriginGit("add", ".bashrc", ".config/timber/config.toml")
	runOriginGit("commit", "-m", "Conflict and add timber config")

	// Local home has an untracked .config/timber/config.toml.
	localTimberDir := filepath.Join(app.home, ".config", "timber")
	require.NoError(t, os.MkdirAll(localTimberDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(localTimberDir, "config.toml"), []byte("local = true\n"), 0o644))

	err := app.run(t.Context(), []string{"update"})
	require.Error(t, err)

	gotTimber, readErr := os.ReadFile(filepath.Join(localTimberDir, "config.toml"))
	require.NoError(t, readErr)
	assert.Equal(t, "local = true\n", string(gotTimber))

	matches, globErr := filepath.Glob(filepath.Join(app.gitDir(), "roam-untracked-*"))
	require.NoError(t, globErr)
	assert.Empty(t, matches)
}

func newEndToEndFixture(t *testing.T) (*app, string, func(...string)) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not found in PATH")
	}
	home := t.TempDir()
	origin := t.TempDir()
	config := fmt.Sprintf(`[user]
	name = Tester
	email = tester@example.com
[url %q]
	insteadOf = git@github.com:tester/dotfiles.git
`, origin)
	configPath := filepath.Join(t.TempDir(), "gitconfig")
	require.NoError(t, os.WriteFile(configPath, []byte(config), 0o644))
	unsetGitEnv(t)
	t.Setenv("GIT_CONFIG_GLOBAL", configPath)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_SSH_COMMAND", "false")

	runOriginGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git, args...)
		cmd.Dir = origin
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	runOriginGit("init", "--initial-branch", "master")
	runOriginGit("config", "receive.denyCurrentBranch", "updateInstead")

	a := &app{
		home:   home,
		git:    git,
		user:   "tester",
		stdin:  bytes.NewReader(nil),
		stdout: io.Discard,
		stderr: io.Discard,
	}
	return a, origin, runOriginGit
}

// unsetGitEnv removes all GIT_* environment variables so git invocations in
// the test are not polluted by the developer's environment, for example when
// the tests run from a hook or during an interactive rebase, which exports
// variables such as GIT_DIR and GIT_INDEX_FILE.
func unsetGitEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		name, _, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, "GIT_") {
			continue
		}
		// t.Setenv registers restoration on cleanup and forbids t.Parallel.
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}
}
