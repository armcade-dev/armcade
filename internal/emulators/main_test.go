package emulators

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
)

// TestMain lets the test binary act as the AppImage the tests install.
func TestMain(m *testing.M) { emulatorstest.Main(m) }
