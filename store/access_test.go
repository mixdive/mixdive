package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// allowedAllProjects lists every file outside this package that may reach
// a project collection across every project, and why. A new caller must be
// added here, in review, with its reason.
var allowedAllProjects = map[string]string{
	"handlers/handlers.go":         "API-key lookup at ingest: a key is unique on the server and decides the project",
	"queue/queue.go":               "what is left to process is one line for the whole server: claiming the oldest item",
	"worker/tick.go":               "queue and increment-marker pruning, the same clock for every project",
	"modules/users/user_delete.go": "finishing user deletions in every project, each then run in its own project",
	"sources/github.go":            "finding the projects whose GitHub releases are due a read, each then read in its own project",
	"modules/feedback/portal.go":   "a feedback portal's address or domain names one project on the server; the request is then served in that project",
	"modules/feedback/domain.go":   "the list of portal domains on the server, which decides that a host name is a portal's (only the names are read)",
}

// allowedDatabase lists every file outside this package that may use the
// raw database, and why.
var allowedDatabase = map[string]string{
	"main.go":                   "module index creation at startup",
	"handlers/storage_stats.go": "collection and database statistics ($collStats, dbStats), which read no documents",
}

// TestRawAccessIsConfined walks every non-test Go file of the repository
// and fails on a call to AllProjects or Database from a file the lists
// above do not name — the review gate for cross-project access.
func TestRawAccessIsConfined(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "web", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "store/") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch sel.Sel.Name {
			case "AllProjects":
				if _, ok := allowedAllProjects[rel]; !ok {
					t.Errorf("%s: AllProjects is not allowed in this file (add it to allowedAllProjects with a reason, or use Data)", fset.Position(call.Pos()))
				}
			case "Database":
				if _, ok := allowedDatabase[rel]; !ok {
					t.Errorf("%s: Database is not allowed in this file (add it to allowedDatabase with a reason, or use Data/Platform)", fset.Position(call.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
