package emulators

import (
	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
)

// Provider finds the builds of one install type on the device.
type Provider interface {
	// Installed returns the installed version of b (found=false when none).
	Installed(b Build) (Version, bool, error)
	// CurrentExecutable returns what runs b's installed version; NotInstalled when there is none.
	CurrentExecutable(b Build) (string, error)
}

// Installations answers for any build what is on the device of it, through the provider of the build's install
// type. Installing and removing stay with the provider that does them: armcade's own Store.
type Installations struct {
	Store Store // the builds armcade installs
}

// NewInstallations returns the installations over store.
func NewInstallations(store Store) Installations { return Installations{Store: store} }

func (i Installations) provider(b Build) Provider {
	if b.Entry.Install.Type == catalog.InstallTypeSystem {
		return System{}
	}
	return i.Store
}

// Managed tells whether armcade installs, updates and removes b itself.
func Managed(b Build) bool { return b.Entry.Install.Type != catalog.InstallTypeSystem }

// Unmanaged is the emulator_unmanaged error of b: what the system installed is its package manager's to change.
func Unmanaged(b Build) *errs.Error {
	return errs.New(errs.CodeEmulatorUnmanaged, errs.Params{"emulator": b.ID},
		b.Name+" is installed by the system: install, update or remove it with its package manager")
}

// Installed returns the installed version of b (found=false when none).
func (i Installations) Installed(b Build) (Version, bool, error) { return i.provider(b).Installed(b) }

// CurrentExecutable returns what runs b's installed version; NotInstalled when there is none.
func (i Installations) CurrentExecutable(b Build) (string, error) {
	return i.provider(b).CurrentExecutable(b)
}

// Ready makes b's installed version ready to run (see Store.Ready); what the system installed already is.
func (i Installations) Ready(b Build) error {
	if !Managed(b) {
		return nil
	}
	return i.Store.Ready(b)
}

// Statuses reports each emulator of among, installed or not.
func (i Installations) Statuses(among []Build) ([]Status, error) {
	out := make([]Status, 0, len(among))
	for _, b := range among {
		v, found, err := i.Installed(b)
		if err != nil {
			return nil, err
		}
		st := Status{ID: b.ID, Name: b.Name, Adapter: b.Emulator.ID(), Systems: b.Emulator.Systems(), Install: b.Entry.Install.Type,
			Installed: found}
		if found {
			st.Current = &v
		}
		out = append(out, st)
	}
	return out, nil
}
