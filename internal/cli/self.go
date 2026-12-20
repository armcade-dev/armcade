package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/selfupdate"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

func newSelfCmd(env *Env) *cobra.Command {
	return newGroupCmd("self", "Manage armcade itself", logged(newSelfUpdateCmd(env)),
		newSelfUninstallCmd(env)) // not logged: it deletes the log
}

type uninstallOutput struct {
	Removed []string `json:"removed"` // armcade's folders that were there
}

func (o uninstallOutput) String() string {
	if len(o.Removed) == 0 {
		return "nothing to remove"
	}
	return "removed " + strings.Join(o.Removed, ", ")
}

func newSelfUninstallCmd(env *Env) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "uninstall --yes",
		Short: "Delete armcade's data: its choices, installed emulators, logs, this binary and its link in ~/.local/bin; emulators' configs, saves and keys stay",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if !yes {
				return errs.UsageOf("self uninstall deletes armcade's data and installed emulators: confirm with --yes")
			}
			out := uninstallOutput{Removed: []string{}}
			for _, dir := range []string{env.Dirs.Config, env.Dirs.Data} {
				if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
				out.Removed = append(out.Removed, dir)
			}
			if link, ok := ourLink(env.Dirs); ok {
				if err := os.Remove(link); err != nil {
					return err
				}
				out.Removed = append(out.Removed, link)
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm: there is no undo")
	return cmd
}

// ourLink returns ~/.local/bin/armcade when it is the link the installer made: one into armcade's data folder. A
// file there, or a link to anything else, is the user's and is not ours to delete.
func ourLink(dirs paths.Dirs) (string, bool) {
	if dirs.Home == "" {
		return "", false
	}
	link := filepath.Join(dirs.Home, ".local", "bin", "armcade")
	target, err := os.Readlink(link)
	if err != nil {
		return "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	rel, err := filepath.Rel(dirs.Data, target)
	return link, err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// selfRepo is the GitHub repository armcade is released from.
const selfRepo = "armcade-dev/armcade"

type selfUpdateOutput struct {
	Current string `json:"current"` // the running armcade's version
	Latest  string `json:"latest"`  // the newest release, or the one asked for with --version
	Updated bool   `json:"updated"`
}

func (o selfUpdateOutput) String() string {
	switch {
	case o.Updated:
		return fmt.Sprintf("updated armcade %s to %s", o.Current, o.Latest)
	case selfupdate.Newer(o.Latest, o.Current):
		return fmt.Sprintf("armcade %s is out (this is %s): armcade self update installs it", o.Latest, o.Current)
	default:
		return fmt.Sprintf("armcade %s is up to date (newest release: %s)", o.Current, o.Latest)
	}
}

func newSelfUpdateCmd(env *Env) *cobra.Command {
	var (
		check bool
		want  string
	)
	cmd := &cobra.Command{
		Use:   "update [--check] [--version <v>]",
		Short: "Replace this armcade with its newest release, checked against the release's SHA256SUMS",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			releases := upstream.GitHub{Client: env.HTTP, URL: env.Releases, Repo: selfRepo,
				VersionFrom: catalog.VersionSourceTag}
			release, err := releases.Release(cmd.Context(), want)
			if err != nil {
				return err
			}
			out := selfUpdateOutput{Current: version, Latest: release.Version}
			install := selfupdate.Newer(release.Version, version)
			if want != "" {
				install = release.Version != version // a version asked for is installed, older or not
			}
			if check || !install {
				return env.Print(out)
			}
			if err := replaceSelf(cmd.Context(), env, release); err != nil {
				return err
			}
			out.Updated = true
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only say whether a newer release is out; download nothing")
	cmd.Flags().StringVar(&want, "version", "", "install this release (v0.1.0), even an older one")
	return cmd
}

// replaceSelf downloads release's binary for the device and puts it in place of the running armcade, once its
// sha256 matches the release's SHA256SUMS: a new file renamed over the old one, so a game running from the old one
// keeps it.
func replaceSelf(ctx context.Context, env *Env, release upstream.Release) error {
	name := "armcade-linux-" + string(env.Arch)
	binary, ok := assetNamed(release, name)
	if !ok {
		return errs.New(errs.CodeBuildUnavailable,
			errs.Params{"emulator": "armcade", "version": release.Version, "arch": env.Arch},
			fmt.Sprintf("armcade %s has no build for %s", release.Version, env.Arch))
	}
	want, err := releaseChecksum(ctx, env, release, name)
	if err != nil {
		return err
	}
	path, err := env.Executable()
	if err == nil {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return fmt.Errorf("finding the running armcade: %w", err)
	}
	body, size, err := upstream.Download(ctx, env.HTTP, binary.URL)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }() // read only
	tmp, err := os.CreateTemp(filepath.Dir(path), ".armcade-update-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already once renamed into place
	sum := sha256.New()
	p := newProgress(env, "download", "armcade", "downloading armcade "+release.Version, size)
	_, err = io.Copy(io.MultiWriter(tmp, sum), p.reader(body))
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != want {
		return invalidRelease(name, fmt.Sprintf("%s of armcade %s does not match its SHA256SUMS", name, release.Version))
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// releaseChecksum returns the sha256 release's SHA256SUMS gives for name.
func releaseChecksum(ctx context.Context, env *Env, release upstream.Release, name string) (string, error) {
	sums, ok := assetNamed(release, "SHA256SUMS")
	if !ok {
		return "", invalidRelease("SHA256SUMS", "armcade "+release.Version+" has no SHA256SUMS to check it against")
	}
	body, _, err := upstream.Download(ctx, env.HTTP, sums.URL)
	if err != nil {
		return "", err
	}
	defer func() { _ = body.Close() }() // read only
	data, err := io.ReadAll(io.LimitReader(body, 1<<16))
	if err != nil {
		return "", err
	}
	sum, ok := selfupdate.Checksum(data, name)
	if !ok {
		return "", invalidRelease(name, "armcade "+release.Version+"'s SHA256SUMS has no line for "+name)
	}
	return sum, nil
}

// invalidRelease is the invalid_file error of file, a file of armcade's release.
func invalidRelease(file, message string) *errs.Error {
	return errs.New(errs.CodeInvalidFile, errs.Params{"file": file}, message)
}

// assetNamed returns release's file called name.
func assetNamed(release upstream.Release, name string) (upstream.Asset, bool) {
	i := slices.IndexFunc(release.Assets, func(a upstream.Asset) bool { return a.Name == name })
	if i < 0 {
		return upstream.Asset{}, false
	}
	return release.Assets[i], true
}
