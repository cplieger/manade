// Command wiregen writes manade's OpenAPI documents and their reference
// pages from its tables. Run it
// from the module root.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/wirespec"
)

func main() {
	if err := run("."); err != nil {
		fmt.Fprintln(os.Stderr, "wiregen:", err)
		os.Exit(1)
	}
}

// run writes the documents below root.
func run(root string) (err error) {
	dir, err := os.MkdirTemp("", "manade-wiregen-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	product, err := wirespec.Product(context.Background(), dir)
	if err != nil {
		return err
	}
	host, err := wirespec.Host()
	if err != nil {
		return err
	}
	write := func(r *wiregen.Registry, document, html, markdown string) error {
		return r.Generate(context.Background(), wiregen.WithOpenAPIFiles(filepath.Join(root, document)),
			wiregen.WithReferenceFiles(filepath.Join(root, html), filepath.Join(root, markdown)))
	}
	return errors.Join(
		write(product, wirespec.ProductDocument, wirespec.ProductReferenceHTML, wirespec.ProductReferenceMD),
		write(host, wirespec.HostDocument, wirespec.HostReferenceHTML, wirespec.HostReferenceMD),
	)
}
