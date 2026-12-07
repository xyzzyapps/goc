package libs_test

import (
	"path/filepath"
	"testing"

	"goc/tests/harness"
)

// TestSDL2Headless links against installed SDL2.dll with SDL_VIDEODRIVER=dummy
// and verifies surface creation, rect fill, blit, and pixel readback headlessly.
func TestSDL2Headless(t *testing.T) {
	_, dir, name, ok := findInstalledDLL("SDL2.dll")
	if !ok {
		t.Skip("SDL2.dll not installed")
	}
	src := filepath.Join(harness.FindRepoRoot(), "tests", "libs", "sdl2", "sdl2_headless.c")
	env := append(withPathPrepend(dir), "SDL_VIDEODRIVER=dummy", "SDL_AUDIODRIVER=dummy")
	want := "sdl2_headless: PASS\n"
	for _, backend := range harness.AllBackends() {
		backend := backend
		t.Run(string(backend), func(t *testing.T) {
			res := harness.CompileAndRun(t, harness.Options{
				Backend:    backend,
				Sources:    []string{src},
				LinkLibs:   []string{trimDLLExt(name)},
				ExtraFlags: []string{"-subsystem", "console"},
				Env:        env,
			})
			harness.CheckResult(t, res, 0, &want, "")
		})
	}
}
