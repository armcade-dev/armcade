package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newEmulatorsFilesCmd(env *Env) *cobra.Command {
	return newGroupCmd("files", "List and install the system files (BIOS, keys, firmware) an emulator reads",
		newFilesListCmd(env), logged(newFilesAddCmd(env)))
}

// systemFile is one system file an emulator reads, and where it has it when installed.
type systemFile struct {
	emulators.SystemFile
	Path string `json:"path,omitempty"` // where the emulator reads it; "" when it is not there
	// Missing says it is to be added: required and not there, nor another file of its set.
	Missing bool `json:"missing"`
}

type filesOutput struct {
	Emulator string       `json:"emulator"`
	Core     string       `json:"core,omitempty"`   // with --core: the files of that core only
	System   systems.ID   `json:"system,omitempty"` // with --system: those it reads for that system only
	Files    []systemFile `json:"files"`
}

func (o filesOutput) String() string {
	rows := make([][]string, len(o.Files))
	for i, f := range o.Files {
		rows[i] = []string{f.Key, requiredText(f.SystemFile), f.Path, f.Help}
	}
	return table([]string{"KEY", "REQUIRED", "INSTALLED", "ACCEPTS"}, rows)
}

// requiredText says in a word whether f is required: on its own, or as one of a set any file of which serves.
func requiredText(f emulators.SystemFile) string {
	switch {
	case !f.Required:
		return "no"
	case f.Set != "":
		return "one of " + f.Set
	}
	return "yes"
}

// files reports the system files b reads and which it has, in its own folders; with a core, a frontend's, those it
// reads, for one system when one is given.
func files(env *Env, b emulators.Build, core, system string) (filesOutput, error) {
	e := b.Emulator
	out := filesOutput{Emulator: e.ID(), Core: core, Files: []systemFile{}}
	user, ok := e.(emulators.SystemFilesUser)
	if !ok {
		return out, nil
	}
	installed, err := env.checker().SystemFiles(b)
	if err != nil {
		return filesOutput{}, err
	}
	list := user.SystemFiles()
	if core != "" {
		if list, out.System, err = coreFiles(e, core, system); err != nil {
			return filesOutput{}, err
		}
	}
	missing := emulators.MissingKeys(list, installed)
	for _, f := range list {
		out.Files = append(out.Files, systemFile{SystemFile: f, Path: installed[f.Key],
			Missing: slices.Contains(missing, f.Key)})
	}
	return out, nil
}

// coreFiles returns the system files core, one of frontend e's, reads, and the system they are for: the one named
// system, or "" for every one the core runs. A system can be given any core (systems use): one not recommended for it
// has no files.
func coreFiles(e emulators.Emulator, core, system string) ([]emulators.SystemFile, systems.ID, error) {
	if err := emulators.CheckCore(core); err != nil {
		return nil, "", err
	}
	user, ok := e.(emulators.CoreFilesUser)
	if !ok {
		return nil, "", errs.UsageOf(e.Name() + " loads no cores")
	}
	var only systems.ID
	if system != "" {
		s, err := findSystem(system)
		if err != nil {
			return nil, "", err
		}
		only = s.ID()
	}
	return user.CoreSystemFiles(core, only), only, nil
}

func newFilesListCmd(env *Env) *cobra.Command {
	var core, system string
	cmd := &cobra.Command{
		Use:   "list <name> [--core <c> [--system <s>]]",
		Short: "List the system files an emulator reads: their keys, which are required and which it has",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if system != "" && core == "" {
				return errs.UsageOf("--system needs --core: the files a core reads for one system")
			}
			b, _, err := env.target(cmd.Context(), args[0], systems.File{})
			if err != nil {
				return err
			}
			out, err := files(env, b, core, system)
			if err != nil {
				return err
			}
			return env.Print(out)
		},
	}
	cmd.Flags().StringVar(&core, "core", "", "a core of a frontend (RetroArch): the files it reads, required when it needs them")
	cmd.Flags().StringVar(&system, "system", "",
		"with --core, one system: the files the core reads for that one, required when its games need them")
	return cmd
}

func newFilesAddCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "add <name> <key>=<path>...",
		Short: "Install copies of system files where an emulator reads them, each under its key (see files list)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, _, err := env.target(cmd.Context(), args[0], systems.File{})
			if err != nil {
				return err
			}
			e, home := b.Emulator, env.homeOf(b)
			picked, err := parseFiles(e, args[1:])
			if err != nil {
				return err
			}
			user := e.(emulators.SystemFilesUser) // parseFiles accepts no key otherwise
			for _, p := range picked {
				if runner, ok := e.(emulators.SystemFileRunner); ok {
					exe, err := emulatorExecutable(cmd.Context(), env, e)
					if err != nil {
						return err
					}
					if err := runner.InstallSystemFileWith(cmd.Context(), home, exe, p.key, p.path); err != nil {
						return err
					}
					continue
				}
				if err := user.InstallSystemFile(home, p.key, p.path); err != nil {
					return err
				}
			}
			out, err := files(env, b, "", "")
			if err != nil {
				return err
			}
			return env.Print(out)
		},
	}
}

// emulatorExecutable returns what runs e's build of the same name, installing its latest release first when it is
// not installed, as run does: an emulator that installs its own system files (RPCS3's firmware) needs to run.
func emulatorExecutable(ctx context.Context, env *Env, e emulators.Emulator) (string, error) {
	b, err := availableBuild(ctx, env, e.ID())
	if err != nil {
		return "", err
	}
	store := emulators.NewStore(env.Dirs, env.Arch)
	if err := store.Ready(b); err != nil {
		return "", err
	}
	exe, err := store.CurrentExecutable(b)
	if errs.CodeOf(err) == errs.CodeEmulatorMissing {
		if _, err := installRelease(ctx, env, b, ""); err != nil {
			return "", err
		}
		exe, err = store.CurrentExecutable(b)
	}
	return exe, err
}

type pickedFile struct{ key, path string }

// parseFiles reads key=path arguments: every key one e reads, given once, and every path there.
func parseFiles(e emulators.Emulator, args []string) ([]pickedFile, error) {
	var keys []string
	if user, ok := e.(emulators.SystemFilesUser); ok {
		for _, f := range user.SystemFiles() {
			keys = append(keys, f.Key)
		}
	}
	var picked []pickedFile
	for _, arg := range args {
		key, path, ok := strings.Cut(arg, "=")
		if !ok || path == "" {
			return nil, errs.UsageOf("want <key>=<path>, got " + arg)
		}
		if !slices.Contains(keys, key) {
			return nil, errs.New(errs.CodeSystemFileUnknown, errs.Params{"emulator": e.ID(), "key": key, "keys": keys},
				fmt.Sprintf("%s reads no %s (it reads: %s)", e.Name(), key, strings.Join(keys, ", ")))
		}
		if slices.ContainsFunc(picked, func(p pickedFile) bool { return p.key == key }) {
			return nil, errs.UsageOf(key + " given twice")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(abs); errors.Is(err, fs.ErrNotExist) {
			return nil, errs.NotFoundOf("file", abs)
		}
		picked = append(picked, pickedFile{key, abs})
	}
	return picked, nil
}
