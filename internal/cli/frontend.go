package cli

import (
	"context"
	"fmt"
	"slices"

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
	for res := range emulators.MissingResources(f, env.home()) {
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
