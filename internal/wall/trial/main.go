// Command trial is the wall without the executor around it, for the trial on a
// machine of its own (tests/next/wall.sh). It is in no image.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/cplieger/manade/internal/wall"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "rules" {
		text, err := wall.Rules{Resolvers: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("8.8.8.8")}, CallPort: 7464, GatePort: 3128}.NFT()
		fmt.Print(text)
		return err
	}
	var meta struct {
		Domains struct {
			Inbound struct {
				Full     []string `json:"full_domains"`
				Wildcard []string `json:"wildcard_domains"`
			} `json:"actions_inbound"`
		} `json:"domains"`
	}
	client := &http.Client{Timeout: 20 * time.Second}
	res, err := client.Get("https://api.github.com/meta")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&meta); err != nil {
		return err
	}
	names := wall.NewNames(meta.Domains.Inbound.Full, meta.Domains.Inbound.Wildcard)
	l, err := net.Listen("tcp4", ":3128")
	if err != nil {
		return err
	}
	fmt.Println("gate open for", names.Len(), "names")
	return wall.NewGate(names, slog.Default()).Serve(context.Background(), l)
}
