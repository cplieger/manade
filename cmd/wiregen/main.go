// Command wiregen writes manade's OpenAPI documents and their reference
// pages from its tables. Run it
// from the module root.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/wirespec"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "wiregen:", err)
		os.Exit(1)
	}
}

var documents = []struct {
	registry             func() (*wiregen.Registry, error)
	path, html, markdown string
}{
	{wirespec.Host, wirespec.HostDocument, wirespec.HostReferenceHTML, wirespec.HostReferenceMD},
	{wirespec.Admin, wirespec.AdminDocument, wirespec.AdminReferenceHTML, wirespec.AdminReferenceMD},
}

func run() error {
	for _, d := range documents {
		r, err := d.registry()
		if err != nil {
			return err
		}
		if err := r.Generate(context.Background(), wiregen.WithOpenAPIFiles(d.path), wiregen.WithReferenceFiles(d.html, d.markdown)); err != nil {
			return err
		}
	}
	return nil
}
