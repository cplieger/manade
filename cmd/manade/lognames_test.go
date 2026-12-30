package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Each line of the log begins with a name of the form area.object.event, so that a rule for
// an alarm and a search find it in the next version too. The version before has its own.
func TestEachLogLineHasAName(t *testing.T) {
	name := regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){2}$`)
	methods := []string{"Debug", "Info", "Warn", "Error", "DebugContext", "InfoContext", "WarnContext", "ErrorContext", "Log", "LogAttrs"}
	files, lines := token.NewFileSet(), 0
	look := func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || !slices.Contains(methods, s.Sel.Name) || len(c.Args) == 0 {
			return true
		}
		if !strings.Contains(strings.ToLower(types.ExprString(c)), "log") {
			return true
		}
		at, on := files.Position(c.Pos()), 0
		switch {
		case strings.HasSuffix(s.Sel.Name, "Context"):
			on = 1
		case s.Sel.Name == "Log" && strings.HasSuffix(types.ExprString(s.X), "warned"): // once a window for each key
			on = 4
		case strings.HasPrefix(s.Sel.Name, "Log"):
			on = 2
		}
		if on >= len(c.Args) {
			return true
		}
		lines++
		l, ok := c.Args[on].(*ast.BasicLit)
		if !ok {
			t.Errorf("%s: the name of the line is not fixed", at)
			return true
		}
		if said, err := strconv.Unquote(l.Value); err != nil || !name.MatchString(said) {
			t.Errorf("%s: %s is no name of the form area.object.event", at, l.Value)
		}
		return true
	}
	for _, root := range []string{".", "../../internal"} {
		if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case d.IsDir() && (d.Name() == "r5" || strings.HasSuffix(d.Name(), "test")):
				return filepath.SkipDir
			case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || path == "main.go":
				return nil
			}
			f, err := parser.ParseFile(files, path, nil, 0)
			if err == nil {
				ast.Inspect(f, look)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if lines < 100 {
		t.Errorf("%d lines looked at, want those of the whole program", lines)
	}
}
