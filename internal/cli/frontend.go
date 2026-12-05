package cli

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

// installResources downloads what b's frontend reads from the buildbot and lacks (emulators.MissingResources): with
// the first install of any of its builds, or after one was deleted. Nothing for an emulator that is no frontend.
func installResources(ctx context.Context, env *Env, b emulators.Build) error {
	f, ok := b.Emulator.(emulators.Frontend)
	if !ok {
		return nil
	}
	for _, res := range emulators.MissingResources(f, env.home()) {
		body, size, err := upstream.Download(ctx, env.HTTP, env.Buildbot+"/"+res.Path)
		if err != nil {
			return err
		}
		p := newProgress(env, "download", f.ID()+"/"+res.Name, fmt.Sprintf("downloading %s's %s", f.Name(), res.Name),
			size)
		err = emulators.InstallResource(res, p.reader(body))
		_ = body.Close() // read only
		if err != nil {
			return err
		}
	}
	return nil
}

// frontendOf returns b's adapter when it is a frontend; a usage error when it loads no cores.
func frontendOf(b emulators.Build) (emulators.Frontend, error) {
	f, ok := b.Emulator.(emulators.Frontend)
	if !ok {
		return nil, errs.UsageOf(b.Name + " loads no cores")
	}
	return f, nil
}

// cores returns the store of f's cores on the device.
func (e *Env) cores(f emulators.Frontend) emulators.CoreStore {
	return emulators.CoresOf(f, e.home(), e.Arch)
}

// coreIndex returns every core the buildbot publishes for the device.
func coreIndex(ctx context.Context, env *Env) ([]upstream.Core, error) {
	return upstream.Cores(ctx, env.HTTP, env.Buildbot, env.Arch)
}

// installCore installs f's core at its newest build in index (read when nil), unless it is that one already.
func installCore(ctx context.Context, env *Env, f emulators.Frontend, core string, index []upstream.Core) (
	emulators.InstalledCore, error) {
	if err := emulators.CheckCore(core); err != nil {
		return emulators.InstalledCore{}, err
	}
	if index == nil {
		var err error
		if index, err = coreIndex(ctx, env); err != nil {
			return emulators.InstalledCore{}, err
		}
	}
	i := slices.IndexFunc(index, func(c upstream.Core) bool { return c.ID == core })
	if i < 0 {
		return emulators.InstalledCore{}, errs.NotFoundOf("core", core)
	}
	store := env.cores(f)
	installed, had, err := store.Find(core)
	if err != nil || (had && installed.Version == index[i].Version) {
		return installed, err
	}
	body, size, err := upstream.Download(ctx, env.HTTP, index[i].URL)
	if err != nil {
		return emulators.InstalledCore{}, err
	}
	defer func() { _ = body.Close() }() // read only
	p := newProgress(env, "download", f.ID()+"/"+core, fmt.Sprintf("downloading %s's core %s %s", f.Name(), core,
		index[i].Version), size)
	return store.Install(core, p.reader(body), index[i].Version)
}

// installCores installs f's cores (see installCore), reading the index once.
func installCores(ctx context.Context, env *Env, f emulators.Frontend, cores []string) ([]emulators.InstalledCore,
	error) {
	if len(cores) == 0 {
		return nil, nil
	}
	index, err := coreIndex(ctx, env)
	if err != nil {
		return nil, err
	}
	out := make([]emulators.InstalledCore, 0, len(cores))
	for _, core := range cores {
		c, err := installCore(ctx, env, f, core, index)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// fetchCore installs what b's frontend lacks to load core, each only when missing: its resources (a system's build
// has none of its own), the core at its newest build.
func fetchCore(ctx context.Context, env *Env, b emulators.Build, core string) error {
	f, err := frontendOf(b)
	if err != nil {
		return err
	}
	if err := installResources(ctx, env, b); err != nil {
		return err
	}
	if _, ok, err := env.cores(f).Find(core); err != nil || ok {
		return err
	}
	_, err = installCore(ctx, env, f, core, nil)
	return err
}

// coresUpdate is what update did, or with --check would do, to a frontend's installed cores.
type coresUpdate struct {
	Emulator string       `json:"emulator"` // the frontend's adapter: "retroarch"
	Cores    []coreUpdate `json:"cores"`
	Error    *errs.Error  `json:"error,omitempty"` // why they could not be checked or updated
}

// coreUpdate is one core of a coresUpdate.
type coreUpdate struct {
	Core    string `json:"core"`
	Current string `json:"current"`
	Latest  string `json:"latest,omitempty"` // "" when the buildbot no longer builds it
	Updated bool   `json:"updated"`
}

// updateCores updates f's installed cores to their newest build, or with check only reports it.
func updateCores(ctx context.Context, env *Env, f emulators.Frontend, check bool) (coresUpdate, error) {
	out := coresUpdate{Emulator: f.ID(), Cores: []coreUpdate{}}
	installed, err := env.cores(f).List()
	if err != nil || len(installed) == 0 {
		return out, err
	}
	index, err := coreIndex(ctx, env)
	if err != nil {
		return out, err
	}
	for _, c := range installed {
		u := coreUpdate{Core: c.ID, Current: c.Version}
		if i := slices.IndexFunc(index, func(x upstream.Core) bool { return x.ID == c.ID }); i >= 0 {
			u.Latest = index[i].Version
		}
		if !check && u.Latest != "" && u.Latest != u.Current {
			if _, err := installCore(ctx, env, f, c.ID, index); err != nil {
				return out, err
			}
			u.Updated = true
		}
		out.Cores = append(out.Cores, u)
	}
	return out, nil
}

// coreOffer is a core the user can pick for a frontend: recommended for the system asked about, or any other.
type coreOffer struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Recommended bool         `json:"recommended"`
	Systems     []systems.ID `json:"systems,omitempty"` // those it is recommended for
	Latest      string       `json:"latest,omitempty"`  // its newest build; "" when the buildbot cannot be read
	Installed   string       `json:"installed,omitempty"`
}

type coresOutput struct {
	Emulator string      `json:"emulator"`
	System   systems.ID  `json:"system,omitempty"`
	Cores    []coreOffer `json:"cores"`
}

func (o coresOutput) String() string {
	rows := make([][]string, len(o.Cores))
	for i, c := range o.Cores {
		recommended := ""
		if c.Recommended {
			recommended = "yes"
		}
		rows[i] = []string{c.ID, c.Name, recommended, c.Latest, c.Installed}
	}
	return table([]string{"CORE", "NAME", "RECOMMENDED", "LATEST", "INSTALLED"}, rows)
}

func newEmulatorsCoresCmd(env *Env) *cobra.Command {
	var system string
	cmd := &cobra.Command{
		Use:   "cores <emulator> [--system <s>]",
		Short: "List the cores a frontend can load: the recommended ones first, then every other one built for the device",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := availableBuild(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			f, err := frontendOf(b)
			if err != nil {
				return err
			}
			if system != "" {
				if _, err := findSystem(system); err != nil {
					return err
				}
			}
			index, err := coreIndex(cmd.Context(), env)
			if err != nil { // offline: the recommended and installed ones still are
				_, _ = fmt.Fprintf(env.Stderr, "cannot read the cores published for %s: %v\n", f.ID(), err)
			}
			installed, err := env.cores(f).List()
			if err != nil {
				return err
			}
			out := coresOutput{Emulator: f.ID(), System: systems.ID(system),
				Cores: offerCores(f, env.home(), systems.ID(system), index, installed)}
			return env.Print(out)
		},
	}
	cmd.Flags().StringVar(&system, "system", "", "recommend the cores of this system (e.g. snes)")
	return cmd
}

// offerCores lists the cores f can load: those recommended for system (for any system when ""), best first, then
// every other one the index or the disk has, by ID. A recommended core the index lacks is not built for the device
// and is left out, unless installed; without an index (offline) every recommended one shows, so the list is never
// empty.
func offerCores(f emulators.Frontend, home emulators.Home, system systems.ID, index []upstream.Core,
	installed []emulators.InstalledCore) []coreOffer {
	recommended := f.Cores()
	if system != "" {
		recommended = emulators.RecommendedCores(f, system)
	}
	offers := []coreOffer{}
	seen := map[string]bool{}
	add := func(id, name string, rec bool, among []systems.ID) {
		if seen[id] {
			return
		}
		seen[id] = true
		o := coreOffer{ID: id, Name: name, Recommended: rec, Systems: among}
		if i := slices.IndexFunc(index, func(c upstream.Core) bool { return c.ID == id }); i >= 0 {
			o.Latest = index[i].Version
		}
		if i := slices.IndexFunc(installed, func(c emulators.InstalledCore) bool { return c.ID == id }); i >= 0 {
			o.Installed = installed[i].Version
		}
		offers = append(offers, o)
	}
	published := func(id string) bool {
		return len(index) == 0 || slices.ContainsFunc(index, func(c upstream.Core) bool { return c.ID == id }) ||
			slices.ContainsFunc(installed, func(c emulators.InstalledCore) bool { return c.ID == id })
	}
	for _, c := range recommended {
		if published(c.ID) {
			add(c.ID, c.Name, true, c.Systems)
		}
	}
	others := make([]string, 0, len(index)+len(installed))
	for _, c := range index {
		others = append(others, c.ID)
	}
	for _, c := range installed {
		others = append(others, c.ID)
	}
	slices.Sort(others)
	for _, id := range others {
		add(id, cmp.Or(coreName(f, home, id), id), false, nil)
	}
	return offers
}

// coreName returns the name f gives core: the one it recommends it under, else the corename of the core's .info,
// among f's resources; "" for none.
func coreName(f emulators.Frontend, home emulators.Home, core string) string {
	if i := slices.IndexFunc(f.Cores(), func(c emulators.Core) bool { return c.ID == core }); i >= 0 {
		return f.Cores()[i].Name
	}
	i := slices.IndexFunc(f.Resources(home), func(r emulators.Resource) bool { return r.Name == "info" })
	if i < 0 {
		return ""
	}
	file, err := os.Open(filepath.Join(f.Resources(home)[i].Dir, strings.TrimSuffix(emulators.CoreFile(core), ".so")+
		".info"))
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }() // read only
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		if ok && strings.TrimSpace(key) == "corename" {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}
