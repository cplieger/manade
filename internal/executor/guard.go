package executor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/wall"
)

const (
	nftWait  = 20 * time.Second
	testWait = 90 * time.Second

	// testPort is a port of the executor that always answers and that no job
	// may reach: a wall test needs a target that is surely there.
	testPort = 7465
)

// Guard keeps the wall: it loads the rules, looks whether they still stand and
// tries them from inside a job's network.
type Guard struct {
	rules string
	// stands is what the kernel answered right after the rules were loaded.
	stands string
	nft    func(ctx context.Context, in string, args ...string) (string, error)
}

// NewGuard is a guard for r.
func NewGuard(r wall.Rules) (*Guard, error) {
	text, err := r.NFT()
	return &Guard{rules: text, nft: nft}, err
}

func nft(ctx context.Context, in string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, nftWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/nft", args...)
	cmd.Stdin = strings.NewReader(in)
	var said strings.Builder
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("nft: %w: %s", err, strings.TrimSpace(said.String()))
	}
	return string(out), nil
}

// Load puts the rules in place and remembers how the kernel lists them.
func (g *Guard) Load(ctx context.Context) error {
	if _, err := g.nft(ctx, g.rules, "-f", "-"); err != nil {
		return err
	}
	var err error
	g.stands, err = g.nft(ctx, "", "-s", "list", "table", "inet", "manade")
	if err == nil && strings.Count(g.stands, "policy drop;") != 3 {
		err = errors.New("the kernel does not list the rules as they were loaded")
	}
	return err
}

// Stands reports whether the rules are still those that were loaded.
func (g *Guard) Stands(ctx context.Context) bool {
	now, err := g.nft(ctx, "", "-s", "list", "table", "inet", "manade")
	return err == nil && g.stands != "" && now == g.stands
}

// script tries what a job may and may not reach. It prints one word for each
// thing that is wrong, and "done" at the end.
const script = `
t() { timeout 5 bash -c "exec 3<>/dev/tcp/$1/$2" 2>/dev/null; }
for a in $CLOSED; do t "$a" $PORT && echo leak; done
if [ -n "$GATE" ]; then
  t "$OUTSIDE" 443 && echo leak
  curl -fsS -o /dev/null --max-time 20 --proxy "$GATE" https://api.github.com/zen || echo no_github
  curl -fsS -o /dev/null --max-time 20 --proxy "$GATE" https://example.com/ 2>/dev/null && echo leak
else
  curl -fsS -o /dev/null --max-time 20 https://api.github.com/zen || echo no_github
fi
echo done`

// Test tries the wall from inside a job's network, once with and once without
// internet. self is the executor's address on the network around it.
func (e *Executor) Test(ctx context.Context, self netip.Addr) (Problem, error) {
	ctx, cancel := context.WithTimeout(ctx, testWait)
	defer cancel()
	// The target must answer the executor, or its silence towards a job says nothing.
	c, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp4", netip.AddrPortFrom(self, testPort).String())
	if err != nil {
		return WallTestFailed, fmt.Errorf("the executor does not reach its own test port: %w", err)
	}
	_ = c.Close()
	found := Problem("")
	for _, internet := range []bool{true, false} {
		p, err := e.testFrom(ctx, internet, self)
		if p == WallOpen {
			return p, err
		}
		if err != nil {
			return WallTestFailed, err
		}
		if p != "" {
			found = p
		}
	}
	return found, nil
}

func (e *Executor) testFrom(ctx context.Context, internet bool, self netip.Addr) (Problem, error) {
	e.mu.Lock()
	image := e.images[BaseImage]
	n, slot, err := e.nets.take(internet)
	e.mu.Unlock()
	if err != nil {
		return "", err
	}
	name := "manade-test-" + n.Name
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := errors.Join(e.docker.RemoveOwned(ctx, name), e.docker.RemoveNetwork(ctx, n.Name)); err != nil {
			e.log.Warn("The wall test was not cleared away; its network stays taken", "error", err)
			return
		}
		e.mu.Lock()
		e.nets.give(slot)
		e.mu.Unlock()
	}()
	if image == "" {
		return "", ErrNoImage
	}
	if err := e.docker.CreateJobNetwork(ctx, n); err != nil {
		return "", err
	}
	env := []string{"CLOSED=" + self.String() + " " + gateway(n).String(), "PORT=" + strconv.Itoa(testPort), "OUTSIDE=140.82.121.4"}
	if !internet {
		env = append(env, "GATE=http://"+netip.AddrPortFrom(gateway(n), GatePort).String())
	}
	yes, pids := true, int64(64)
	res := e.docker.Create(ctx, name, &docker.CreateRequest{
		Image: image, Entrypoint: []string{"bash", "-c", script}, Env: env,
		HostConfig: docker.HostConfig{
			NetworkMode: n.Name, Init: &yes, CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges:true"},
			Memory: 128 << 20, MemorySwap: 128 << 20, NanoCPUs: 500_000_000, PidsLimit: &pids,
			LogConfig: docker.LogConfig{Type: "json-file"},
		},
	})
	if res.Err == nil {
		res = e.docker.Start(ctx, res.ID)
	}
	if res.Err != nil {
		return "", res.Err
	}
	for {
		ctr, found, err := e.docker.InspectContainer(ctx, name)
		if err != nil || !found {
			return "", errors.Join(errors.New("the wall test went away"), err)
		}
		if ctr.State.Status == docker.StateExited {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	lines, err := e.docker.Logs(ctx, name, 50)
	if err != nil {
		return "", err
	}
	return verdict(lines)
}

// verdict reads what the script printed. A test that did not come to its end
// proves nothing.
func verdict(lines []string) (Problem, error) {
	p, ended := Problem(""), false
	for _, l := range lines {
		switch strings.TrimSpace(l) {
		case "leak":
			return WallOpen, nil
		case "no_github":
			p = WallNoGitHub
		case "done":
			ended = true
		}
	}
	if !ended {
		return "", errors.New("the wall test did not come to its end")
	}
	return p, nil
}
