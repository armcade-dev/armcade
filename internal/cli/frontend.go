package cli

import (
	"context"
	"fmt"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/upstream"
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
