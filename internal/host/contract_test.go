package host

import (
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/hostapi/hostapitest"
)

func TestTheHostKeepsTheHostAPIContract(t *testing.T) {
	hostapitest.Run(t, func(t *testing.T) *hostapitest.Fixture {
		sec := sectionOf(1, lanHost, smallJSON)
		s, _, run := upSupervisor(t, sec)
		s.opts.Version = testBuild
		serving(t, s, newFakeRunnerDaemon(), &fakeImages{notReady: map[string]hostapi.ProfileStatus{}})
		changing(t, s, run)
		return &hostapitest.Fixture{
			Handler: hostapi.NewServer(&backend{s: s}, s.instance, s.log).Handler(),
			Section: sec, Restart: sectionOf(2, dnsHost, smallJSON), Profile: "small",
		}
	})
}
