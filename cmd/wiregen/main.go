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

func run() error {
	r, err := wirespec.Host()
	if err != nil {
		return err
	}
	ts, err := os.MkdirTemp("", "manade-wiregen-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(ts) }()
	return r.Generate(context.Background(), options(ts)...)
}

// options are the generator's options, the same for Generate and the
// freshness test's Check. ts takes the TypeScript files wiregen writes for
// the registered types, which nothing in manade reads, so only the document
// is committed.
func options(ts string) []wiregen.Option {
	return []wiregen.Option{wiregen.WithTSDir(ts), wiregen.WithOpenAPIFiles(wirespec.HostDocument)}
}
