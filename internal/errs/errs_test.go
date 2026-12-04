package errs

import (
	"errors"
	"fmt"
	"testing"
)

func TestCodeOf(t *testing.T) {
	coded := NotFoundOf("emulator", "cemu")
	tests := map[string]struct {
		err  error
		want Code
	}{
		"coded":   {coded, CodeNotFound},
		"wrapped": {fmt.Errorf("install: %w", coded), CodeNotFound},
		"joined":  {errors.Join(errors.New("log write failed"), coded), CodeNotFound},
		"plain":   {errors.New("boom"), ""},
		"nil":     {nil, ""},
	}
	for name, tt := range tests {
		if got := CodeOf(tt.err); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}
