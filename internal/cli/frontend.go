package cli

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/upstream"
)

// installResources downloads what b's frontend reads from the buildbot and lacks (emulators.MissingResources): with
// the first install of any of its builds, or after one was deleted. Nothing for an emulator that is no frontend.
func installResources(ctx context.Context, env *Env, b emulators.Build) error {
	f, ok := b.Emulator.(emulators.Frontend)
	if !ok {
		return nil
	}
	for res := range emulators.MissingResources(f, env.homeOf(b)) {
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

// coreBuilds finds the newest build of a frontend's cores for the device, each asked once: of a core with an origin
// of its own in its project's releases, of any other in the buildbot's index, read when one is first asked for.
type coreBuilds struct {
	env    *Env
	f      emulators.Frontend
	index  func() ([]upstream.Core, error)
	origin map[string]func() (upstream.Core, error) // by core
}

func newCoreBuilds(ctx context.Context, env *Env, f emulators.Frontend) *coreBuilds {
	b := &coreBuilds{env: env, f: f, origin: map[string]func() (upstream.Core, error){},
		index: sync.OnceValues(func() ([]upstream.Core, error) {
			return upstream.Cores(ctx, env.HTTP, env.Buildbot, env.Arch)
		})}
	if f == nil {
		return b
	}
	for _, c := range f.Cores() {
		if c.Origin == nil {
			continue
		}
		origin := *c.Origin
		if origin.Type == catalog.OriginTypeGitHub {
			origin.URL = cmp.Or(origin.URL, env.Releases)
		}
		b.origin[c.ID] = sync.OnceValues(func() (upstream.Core, error) {
			return upstream.CoreFrom(ctx, env.HTTP, f.ID(), c.ID, origin, env.Arch)
		})
	}
	return b
}

// latest returns the newest build of core; ok is false when the buildbot builds none for the device. A core of its
// own origin that publishes none is build_unavailable: armcade knows the core, its project has no build of it.
func (b *coreBuilds) latest(core string) (c upstream.Core, ok bool, err error) {
	if own, ok := b.origin[core]; ok {
		c, err = own()
		return c, err == nil, err
	}
	index, err := b.index()
	if err != nil {
		return upstream.Core{}, false, err
	}
	i := slices.IndexFunc(index, func(c upstream.Core) bool { return c.ID == core })
	if i < 0 {
		return upstream.Core{}, false, nil
	}
	return index[i], true, nil
}

// installCore installs f's core at its newest build among builds (f's own when nil), unless it is that one already.
// A build with a checksum is checked against it as it downloads.
func installCore(ctx context.Context, env *Env, f emulators.Frontend, core string, builds *coreBuilds) (
	emulators.InstalledCore, error) {
	if err := emulators.CheckCore(core); err != nil {
		return emulators.InstalledCore{}, err
	}
	if builds == nil {
		builds = newCoreBuilds(ctx, env, f)
	}
	latest, ok, err := builds.latest(core)
	if err != nil {
		return emulators.InstalledCore{}, err
	}
	if !ok {
		return emulators.InstalledCore{}, errs.NotFoundOf("core", core)
	}
	store := env.cores(f)
	installed, had, err := store.Find(core)
	if err != nil || (had && installed.Version == latest.Version) {
		return installed, err
	}
	var sum string
	if latest.SumURL != "" {
		if sum, err = upstream.SHA256(ctx, env.HTTP, latest.SumURL); err != nil {
			return emulators.InstalledCore{}, err
		}
	}
	body, size, err := upstream.Download(ctx, env.HTTP, latest.URL)
	if err != nil {
		return emulators.InstalledCore{}, err
	}
	defer func() { _ = body.Close() }() // read only
	p := newProgress(env, "download", f.ID()+"/"+core, fmt.Sprintf("downloading %s's core %s %s", f.Name(), core,
		latest.Version), size)
	r := p.reader(body)
	if sum != "" {
		r = upstream.Checked(r, sum, latest.URL)
	}
	return store.Install(core, r, latest.Version)
}

// installCores installs f's cores (see installCore), reading the buildbot's index once.
func installCores(ctx context.Context, env *Env, f emulators.Frontend, cores []string) ([]emulators.InstalledCore,
	error) {
	if len(cores) == 0 {
		return nil, nil
	}
	builds := newCoreBuilds(ctx, env, f)
	out := make([]emulators.InstalledCore, 0, len(cores))
	for _, core := range cores {
		c, err := installCore(ctx, env, f, core, builds)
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
	Core    string      `json:"core"`
	Current string      `json:"current"`
	Latest  string      `json:"latest,omitempty"` // "" when nothing builds it any longer
	Updated bool        `json:"updated"`
	Error   *errs.Error `json:"error,omitempty"` // why this one could not be checked or updated
}

// updateCores updates f's installed cores to their newest build, or with check only reports it. A core that cannot
// be checked or updated carries its error and the others go on.
func updateCores(ctx context.Context, env *Env, f emulators.Frontend, check bool) (coresUpdate, error) {
	out := coresUpdate{Emulator: f.ID(), Cores: []coreUpdate{}}
	installed, err := env.cores(f).List()
	if err != nil || len(installed) == 0 {
		return out, err
	}
	builds := newCoreBuilds(ctx, env, f)
	for _, c := range installed {
		u := coreUpdate{Core: c.ID, Current: c.Version}
		latest, ok, err := builds.latest(c.ID)
		if ok {
			u.Latest = latest.Version
		}
		if err == nil && !check && ok && u.Latest != u.Current {
			_, err = installCore(ctx, env, f, c.ID, builds)
			u.Updated = err == nil
		}
		if errs.CodeOf(err) == errs.CodeCancelled {
			return out, err
		}
		if err != nil { // one failing must not hide what happened to the others
			u.Error = asError(err, false)
		}
		out.Cores = append(out.Cores, u)
	}
	return out, nil
}
