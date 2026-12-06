package github

import (
	"slices"
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

func TestAJITRegistrationStartsGitHubsAgent(t *testing.T) {
	a := JIT{Config: "eyJyZWdpc3RyYXRpb24iOiJ0ZXN0In0=", RunnerID: 9}.Agent()
	want := []hostapi.EnvVar{{Name: "ACTIONS_RUNNER_INPUT_JITCONFIG", Value: "eyJyZWdpc3RyYXRpb24iOiJ0ZXN0In0=", Secret: true}}
	if !slices.Equal(a.Env, want) {
		t.Errorf("env = %+v, want the JIT configuration as the runner's one secret variable", a.Env)
	}
}
