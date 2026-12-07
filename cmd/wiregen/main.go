// Command wiregen writes manade's OpenAPI documents from its tables. Run it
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
	registry func() (*wiregen.Registry, error)
	path     string
}{
	{wirespec.Host, wirespec.HostDocument},
	{wirespec.Admin, wirespec.AdminDocument},
}

func run() error {
	ts, err := os.MkdirTemp("", "manade-wiregen-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(ts) }()
	for _, d := range documents {
		r, err := d.registry()
		if err != nil {
			return err
		}
		if err := r.Generate(context.Background(), options(ts, d.path)...); err != nil {
			return err
		}
	}
	return nil
}

// options are the generator's options for the document at path, the same
// for Generate and the freshness test's Check. ts takes the TypeScript files
// wiregen writes for the registered types, which nothing in manade reads,
// so only the documents are committed.
func options(ts, path string) []wiregen.Option {
	return []wiregen.Option{wiregen.WithTSDir(ts), wiregen.WithOpenAPIFiles(path)}
}
