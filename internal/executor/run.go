package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cplieger/manade/internal/docker"
	"github.com/cplieger/manade/internal/wall"
)

// BaseImage is the job image every executor has; the wall is tested with it.
const BaseImage = "base"

const (
	daemonSocket = "/run/manade-docker.sock"
	dataRoot     = "/var/lib/docker"

	daemonStart = 2 * time.Minute
	daemonStop  = 40 * time.Second
	lookEvery   = time.Second
	standEvery  = 3 * time.Second
	testEvery   = 10 * time.Minute
	retryTest   = 30 * time.Second
	fetchEvery  = time.Hour
	namesEvery  = 6 * time.Hour
)

// Names answers the list of GitHub's own hosts.
type Names func(ctx context.Context) (*wall.Names, error)

// Run is the executor's whole life: the wall first, then Docker, then the
// test, then jobs. serve answers the centre's calls until its context ends. When
// ctx ends, Run waits for the running jobs before it stops Docker.
func Run(ctx context.Context, cfg *Config, names Names, log *slog.Logger, serve func(ctx context.Context, e *Executor) error) error {
	if err := noIPv6("/proc/sys/net/ipv6/conf"); err != nil {
		return err
	}
	self, err := address(cfg.Subnet)
	if err != nil {
		return err
	}
	guard, err := NewGuard(wall.Rules{Resolvers: cfg.Resolvers, CallPort: cfg.CallPort, GatePort: GatePort})
	if err != nil {
		return err
	}
	if err := guard.Load(ctx); err != nil {
		return fmt.Errorf("the wall was not built, so nothing starts: %w", err)
	}
	log.Info("The wall stands")

	life, end := context.WithCancel(context.WithoutCancel(ctx)) // outlives ctx, for the jobs that finish
	defer end()
	daemon, err := startDaemon(cfg.Resolvers, os.Stderr)
	if err != nil {
		return err
	}
	defer daemon.stop()
	client, err := daemon.client(ctx)
	if err != nil {
		return err
	}
	defer client.Close()

	e := New(cfg, client, log)
	if err := e.Clean(ctx); err != nil {
		return fmt.Errorf("clearing away what the last run left: %w", err)
	}
	failed := make(chan error, 4)
	start := func(what string, f func(context.Context) error) {
		go func() {
			if err := f(life); life.Err() == nil {
				failed <- fmt.Errorf("%s ended: %w", what, err)
			}
		}()
	}
	gate := wall.NewGate(wall.NewNames([]string{"api.github.com"}, nil), log)
	start("the gate", func(ctx context.Context) error { return listen(ctx, GatePort, gate.Serve) })
	start("the test port", func(ctx context.Context) error { return listen(ctx, testPort, answer) })
	start("the calls", func(ctx context.Context) error { return serve(ctx, e) })
	go every(life, namesEvery, retryTest, func(ctx context.Context) bool {
		list, err := names(ctx)
		if err != nil || list.Len() == 0 {
			log.Warn("GitHub's list of its hosts was not read; the last one stays", "error", err)
			return false
		}
		gate.Use(list)
		return true
	})
	fetched := make(chan struct{}, 1)
	go every(life, fetchEvery, time.Minute, func(ctx context.Context) bool {
		err := e.Fetch(ctx)
		if err != nil {
			log.Warn("Not every job image is up to date", "error", err)
		}
		select {
		case fetched <- struct{}{}:
		default:
		}
		return err == nil
	})
	go e.watch(life, guard, self, fetched)

	select {
	case err = <-failed:
	case <-daemon.done:
		err = errors.New("Docker ended by itself")
	case <-ctx.Done():
		log.Info("The executor is being stopped; running jobs may finish", "at_most", cfg.Finish)
		if left := e.Finish(life); left > 0 {
			log.Warn("Jobs were still running at the end of the time", "jobs", left)
		}
	}
	return err
}

// watch looks after the runners and the wall.
func (e *Executor) watch(ctx context.Context, guard *Guard, self netip.Addr, fetched <-chan struct{}) {
	look, stand := time.NewTicker(lookEvery), time.NewTicker(standEvery)
	defer look.Stop()
	defer stand.Stop()
	test := time.NewTimer(testEvery)
	select { // the first test needs an image
	case <-fetched:
	case <-ctx.Done():
		return
	}
	test.Reset(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
			if err := e.Look(ctx); err != nil && ctx.Err() == nil {
				e.log.Warn("The runners were not looked at", "error", err)
			}
		case <-stand.C:
			if guard.Stands(ctx) || ctx.Err() != nil {
				continue
			}
			e.log.Error("The rules of the wall are not those that were loaded")
			loaded := guard.Load(ctx) // closes the hole; what ran meanwhile is not trusted
			e.SetWall(ctx, WallOpen)
			if loaded != nil {
				e.log.Error("The wall was not built again", "error", loaded)
				continue
			}
			test.Reset(0)
		case <-test.C:
			p, err := e.Test(ctx, self)
			if err != nil {
				e.log.Error("The wall was not tested", "error", err)
			}
			if ctx.Err() != nil {
				return
			}
			e.SetWall(ctx, p)
			next := testEvery
			if p != "" {
				next = retryTest
			}
			test.Reset(next)
		}
	}
}

// every calls f now and then after each pause, a short one while f fails.
func every(ctx context.Context, pause, retry time.Duration, f func(context.Context) bool) {
	for {
		wait := pause
		if !f(ctx) {
			wait = retry
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func listen(ctx context.Context, port uint16, serve func(context.Context, net.Listener) error) error {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", netip.AddrPortFrom(netip.IPv4Unspecified(), port).String())
	if err != nil {
		return err
	}
	return serve(ctx, l)
}

// answer takes connections and closes them.
func answer(ctx context.Context, l net.Listener) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		_ = c.Close()
	}
}

// noIPv6 switches IPv6 off in the executor's own network, for every interface
// that is there and every one to come.
func noIPv6(dir string) error {
	for _, name := range []string{"all", "default"} {
		p := filepath.Join(dir, name, "disable_ipv6")
		if now, err := os.ReadFile(p); errors.Is(err, os.ErrNotExist) || (err == nil && len(now) > 0 && now[0] == '1') {
			continue // the kernel has no IPv6, or it is off
		}
		if err := os.WriteFile(p, []byte("1"), 0o644); err != nil { //nolint:gosec // G306: a file of the kernel
			return fmt.Errorf("IPv6 cannot be switched off (does the container run privileged?): %w", err)
		}
	}
	return nil
}

// address is the executor's address on the network around it.
func address(jobs netip.Prefix) (netip.Addr, error) {
	all, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(n.IP)
		if ip = ip.Unmap(); !ok || !ip.Is4() || ip.IsLoopback() || jobs.Contains(ip) {
			continue
		}
		if ones, _ := n.Mask.Size(); netip.PrefixFrom(ip, ones).Overlaps(jobs) {
			return netip.Addr{}, fmt.Errorf("the network around the executor overlaps %s, from which the jobs get theirs", jobs)
		}
		return ip, nil
	}
	return netip.Addr{}, errors.New("the executor's container has no IPv4 network")
}

type daemon struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func startDaemon(resolvers []netip.Addr, out io.Writer) (*daemon, error) {
	if err := os.Remove("/var/run/docker.pid"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	args := []string{
		"dockerd", "--host=unix://" + daemonSocket, "--data-root=" + dataRoot, "--storage-driver=overlay2",
		"--bridge=none", "--ip6tables=false", "--shutdown-timeout=20", "--log-level=warn",
	}
	for _, r := range resolvers {
		args = append(args, "--dns="+r.String())
	}
	cmd := exec.Command("dind", args...) //nolint:gosec // G204: the arguments are ours
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a signal to the executor is not one to Docker
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting Docker: %w", err)
	}
	d := &daemon{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(d.done) }()
	return d, nil
}

func (d *daemon) client(ctx context.Context) (*docker.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, daemonStart)
	defer cancel()
	for {
		c, err := docker.Dial(ctx, daemonSocket, func(string, time.Duration) {})
		if err == nil {
			return c, nil
		}
		select {
		case <-d.done:
			return nil, fmt.Errorf("Docker did not start: %w", err)
		case <-ctx.Done():
			return nil, fmt.Errorf("Docker did not answer: %w", err)
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func (d *daemon) stop() {
	_ = d.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-d.done:
	case <-time.After(daemonStop):
		_ = d.cmd.Process.Kill()
		<-d.done
	}
}

// GitHubNames reads GitHub's list of the hosts its runner needs.
func GitHubNames(ctx context.Context) (*wall.Names, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/meta", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var meta struct {
		Domains struct {
			Inbound struct {
				Full     []string `json:"full_domains"`
				Wildcard []string `json:"wildcard_domains"`
			} `json:"actions_inbound"`
		} `json:"domains"`
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&meta); err != nil {
		return nil, err
	}
	return wall.NewNames(meta.Domains.Inbound.Full, meta.Domains.Inbound.Wildcard), nil
}
