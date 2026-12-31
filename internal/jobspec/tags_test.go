package jobspec

import (
	"testing"

	"github.com/cplieger/manade/internal/config"
)

func TestImageRef(t *testing.T) {
	for version, want := range map[string]string{
		"v1.0.0-dev.9":  RunnerImages + "base:dev",
		"v1.2.0":        RunnerImages + "base:v1",
		"v2.0.0":        RunnerImages + "base:v2",
		"v2.1.0-rc.1":   RunnerImages + "base:dev",
		"dev":           RunnerImages + "base:dev",
		"v1.2":          RunnerImages + "base:dev",
		"v1.2.3\nextra": RunnerImages + "base:dev",
	} {
		if got := ImageRef(&config.Profile{Image: "base"}, version); got != want {
			t.Errorf("ImageRef at %q = %s, want %s", version, got, want)
		}
	}
	if got := ImageRef(&config.Profile{Image: "registry.example/team/runner:7"}, "v1.2.0"); got != "registry.example/team/runner:7" {
		t.Errorf("ImageRef of an image field = %s", got)
	}
}
