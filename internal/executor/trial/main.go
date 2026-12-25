// Command trial is an executor without a centre, for tests/next/executor.sh. It
// takes its orders on a socket inside its own container. It is in no image.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/cplieger/manade/internal/executor"
)

const socket = "/trial.sock"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "trial:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 {
		return ask(os.Args[1], os.Args[2:])
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	cfg := &executor.Config{
		Resolvers: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")},
		Images:    map[string]string{"base": "ghcr.io/cplieger/manade-runner:base-dev", "trial": "trial:local"},
		Subnet:    netip.MustParsePrefix("10.201.0.0/16"), CallPort: 7464, Finish: 40 * time.Second,
		Limits: executor.Limits{MilliCPUs: 3000, Memory: 4 << 30},
	}
	return executor.Run(ctx, cfg, executor.GitHubNames, slog.Default(), serve)
}

func serve(ctx context.Context, e *executor.Executor) error {
	_ = os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(e.State(r.Context(), ^uint64(0)))
	})
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		var o executor.Order
		if err := json.NewDecoder(r.Body).Decode(&o); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		got, err := e.Start(r.Context(), o)
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		_ = json.NewEncoder(w).Encode(got)
	})
	mux.HandleFunc("/fetch", func(_ http.ResponseWriter, r *http.Request) { _ = e.Fetch(r.Context()) })
	mux.HandleFunc("/log", func(w http.ResponseWriter, r *http.Request) {
		lines, _, _ := e.Log(r.Context(), r.URL.Query().Get("name"))
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: time.Minute}
	defer context.AfterFunc(ctx, func() { _ = srv.Close() })()
	return srv.Serve(l)
}

// ask sends one order: state, fetch, log NAME, or start NAME INTERNET SCRIPT.
func ask(what string, args []string) error {
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	url, body := "http://trial/"+what, io.Reader(nil)
	switch what {
	case "log":
		url += "?name=" + args[0]
	case "start":
		internet, err := strconv.ParseBool(args[1])
		if err != nil {
			return err
		}
		r, w := io.Pipe()
		go func() {
			_ = w.CloseWithError(json.NewEncoder(w).Encode(executor.Order{
				Name: args[0], Profile: "default", Image: "trial", MilliCPUs: 1000, Memory: 512 << 20, PIDs: 256, Minutes: 5, Internet: internet, Ticket: args[2],
			}))
		}()
		body = r
	}
	res, err := client.Post(url, "application/json", body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if _, err := io.Copy(os.Stdout, res.Body); err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("answered %s", res.Status)
	}
	return nil
}
