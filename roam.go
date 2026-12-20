package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"

	"github.com/spf13/cobra"
)

const (
	defaultBranch = "master"
	defaultRemote = "origin"
)

type app struct {
	home   string
	git    string
	user   string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
}

func newApp() (*app, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, err
	}
	username := os.Getenv("USER")
	if username == "" {
		if u, err := user.Current(); err == nil {
			username = u.Username
		}
	}
	return &app{
		home:   home,
		git:    git,
		user:   username,
		stdin:  os.Stdin,
		stdout: os.Stdout,
		stderr: os.Stderr,
	}, nil
}

func (a *app) command() *cobra.Command {
	root := &cobra.Command{
		Use:                "roam",
		Short:              "Manage dotfiles with a bare Git repository",
		Long:               "Use roam like git, with extra commands for a home-directory work tree.",
		Version:            version,
		SilenceUsage:       true,
		SilenceErrors:      true,
		DisableFlagParsing: true,
		Args:               cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || isHelpArg(args) {
				return cmd.Help()
			}
			if isVersionArg(args) {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s version %s\n", cmd.DisplayName(), cmd.Version)
				return err
			}
			if isGitVersionArg(args) {
				return a.runGit(cmd.Context(), "--version")
			}
			return a.runGit(cmd.Context(), args...)
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.SetHelpCommand(&cobra.Command{Use: "no-help", Hidden: true})
	root.AddCommand(
		a.setupCommand(),
		a.updateCommand(),
		a.syncCommand(),
		completionCommand(a),
	)
	return root
}

func (a *app) defaultRepo() string {
	return a.user + "/dotfiles"
}

func (a *app) ensureRemote(ctx context.Context, name, url string) error {
	if a.hasRemote(ctx, name) {
		return a.runGit(ctx, "remote", "set-url", name, url)
	}
	return a.runGit(ctx, "remote", "add", name, url)
}

func (a *app) gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmdArgs := make([]string, 0, 4+len(args))
	cmdArgs = append(cmdArgs, "--git-dir", a.gitDir(), "--work-tree", a.home)
	cmdArgs = append(cmdArgs, args...)
	return exec.CommandContext(ctx, a.git, cmdArgs...)
}

func (a *app) gitDir() string {
	return filepath.Join(a.home, ".dotfiles.git")
}

func (a *app) gitOutput(ctx context.Context, args ...string) ([]byte, error) {
	cmd := a.gitCommand(ctx, args...)
	cmd.Dir = a.home
	cmd.Stdin = bytes.NewReader(nil)
	return cmd.Output()
}

func (a *app) hasRemote(ctx context.Context, name string) bool {
	out, err := a.gitOutput(ctx, "remote")
	if err != nil {
		return false
	}
	for line := range bytes.SplitSeq(out, []byte{'\n'}) {
		if string(bytes.TrimRight(line, "\r")) == name {
			return true
		}
	}
	return false
}

func (a *app) run(ctx context.Context, args []string) error {
	cmd := a.command()
	cmd.SetArgs(args)
	cmd.SetIn(a.stdin)
	cmd.SetOut(a.stdout)
	cmd.SetErr(a.stderr)
	return cmd.ExecuteContext(ctx)
}

func (a *app) runGit(ctx context.Context, args ...string) error {
	cmd := a.gitCommand(ctx, args...)
	cmd.Stdin = a.stdin
	cmd.Stdout = a.stdout
	cmd.Stderr = a.stderr
	return cmd.Run()
}

func (a *app) runPreservingUntracked(ctx context.Context, candidates []string, gitArgs ...string) error {
	paths := a.untrackedExisting(ctx, candidates)
	if len(paths) == 0 {
		return a.runGit(ctx, gitArgs...)
	}
	stash, err := stashUntracked(a.home, a.gitDir(), paths)
	if err != nil {
		return err
	}
	runErr := a.runGit(ctx, gitArgs...)
	restoreErr := stash.restore()
	if restoreErr != nil {
		if runErr != nil {
			_, _ = fmt.Fprintln(a.stderr, restoreErr)
			return runErr
		}
		return restoreErr
	}
	return runErr
}

func (a *app) setup(ctx context.Context, repo, branch string) error {
	if err := a.runGit(ctx, "init"); err != nil {
		return err
	}
	if err := a.runGit(ctx, "config", "status.showUntrackedFiles", "no"); err != nil {
		return err
	}
	origin := "git@github.com:" + repo + ".git"
	if err := a.ensureRemote(ctx, defaultRemote, origin); err != nil {
		return err
	}
	if err := a.runGit(ctx, "fetch", defaultRemote); err != nil {
		return err
	}
	out, err := a.gitOutput(ctx, "ls-tree", "-r", "--name-only", "-z", defaultRemote+"/"+branch)
	if err != nil {
		return a.runGit(ctx, "checkout", branch)
	}
	return a.runPreservingUntracked(ctx, parseNullPaths(out), "checkout", branch)
}

func (a *app) setupCommand() *cobra.Command {
	repo := a.defaultRepo()
	branch := defaultBranch
	cmd := &cobra.Command{
		Use:           "setup",
		Short:         "Initialize the dotfiles repository",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.setup(cmd.Context(), repo, branch)
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "r", repo, "repo name")
	cmd.Flags().StringVarP(&branch, "branch", "b", branch, "branch name")
	return cmd
}

func (a *app) sync(ctx context.Context) error {
	if err := a.update(ctx); err != nil {
		return err
	}
	return a.runGit(ctx, "push")
}

func (a *app) syncCommand() *cobra.Command {
	return &cobra.Command{
		Use:           "sync",
		Short:         "Update and push",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.sync(cmd.Context())
		},
	}
}

func (a *app) untrackedExisting(ctx context.Context, candidates []string) []string {
	existing := existingFiles(a.home, candidates)
	if len(existing) == 0 {
		return nil
	}
	args := make([]string, 0, 3+len(existing))
	args = append(args, "ls-files", "-z", "--")
	args = append(args, existing...)
	out, err := a.gitOutput(ctx, args...)
	if err != nil {
		return existing
	}
	tracked := make(map[string]struct{})
	for _, p := range parseNullPaths(out) {
		tracked[p] = struct{}{}
	}
	var untracked []string
	for _, p := range existing {
		if _, ok := tracked[p]; !ok {
			untracked = append(untracked, p)
		}
	}
	return untracked
}

func (a *app) update(ctx context.Context) error {
	if err := a.runGit(ctx, "fetch"); err != nil {
		return err
	}
	out, err := a.gitOutput(ctx, "diff", "--no-renames", "--name-only", "--diff-filter=A", "-z", "HEAD", "@{u}")
	if err != nil {
		return a.runGit(ctx, "rebase", "--autostash")
	}
	return a.runPreservingUntracked(ctx, parseNullPaths(out), "rebase", "--autostash")
}

func (a *app) updateCommand() *cobra.Command {
	return &cobra.Command{
		Use:           "update",
		Short:         "Fetch and rebase with autostash",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.update(cmd.Context())
		},
	}
}
