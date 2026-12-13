package internal_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "github.com/bow/intraview/apps/api/"

// knownLegacyViolations tracks documented P1-1 baseline violations in docs/testing-plan.md.
// Adding new entries is forbidden; remove entries as P1-1 completes.
var knownLegacyViolations = map[string]bool{
	"internal/infrastructure/livekit->internal/interfaces/http": true,
	"internal/infrastructure/queue->internal/application":       true,
}

func TestArchitectureBoundaries(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relDir := filepath.ToSlash(filepath.Dir(path))
		pkg := "internal"
		if relDir != "." {
			pkg = "internal/" + relDir
		}
		if strings.HasPrefix(pkg, "internal/testkit") {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}

		for _, imp := range f.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			checkImportRule(t, path, pkg, impPath)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
}

func checkImportRule(t *testing.T, file, pkg, impPath string) {
	t.Helper()
	isInternal := strings.HasPrefix(impPath, modulePrefix)
	target := strings.TrimPrefix(impPath, modulePrefix)
	edge := pkg + "->" + target
	if knownLegacyViolations[edge] {
		return
	}

	switch {
	case pkg == "internal/domain":
		if strings.Contains(impPath, ".") {
			t.Errorf("%s: domain must import stdlib only, found %q", file, impPath)
		}
	case pkg == "internal/application":
		if isInternal && (strings.HasPrefix(target, "internal/infrastructure") ||
			strings.HasPrefix(target, "internal/interfaces") ||
			strings.HasPrefix(target, "cmd/")) {
			t.Errorf("%s: application must not import %q", file, impPath)
		}
		if strings.Contains(impPath, "jackc/pgx") || strings.Contains(impPath, "riverqueue/river") || strings.Contains(impPath, "danielgtaylor/huma") {
			t.Errorf("%s: application must not import framework/driver %q", file, impPath)
		}
	case strings.HasPrefix(pkg, "internal/infrastructure"):
		if isInternal && (strings.HasPrefix(target, "internal/interfaces") || strings.HasPrefix(target, "cmd/")) {
			t.Errorf("%s: infrastructure must not import %q", file, impPath)
		}
		if isInternal && strings.HasPrefix(target, "internal/application") {
			t.Errorf("%s: infrastructure adapter must not import application (%q)", file, impPath)
		}
		if !strings.HasPrefix(pkg, "internal/infrastructure/llm") && (strings.Contains(impPath, "openrouter") || strings.Contains(impPath, "groq")) {
			t.Errorf("%s: LLM SDK/pkg %q restricted to infrastructure/llm", file, impPath)
		}
	case strings.HasPrefix(pkg, "internal/interfaces/http"):
		if isInternal && strings.HasPrefix(target, "internal/infrastructure/postgres") {
			t.Errorf("%s: HTTP interface must not bypass application to import %q", file, impPath)
		}
		if strings.Contains(impPath, "jackc/pgx") || strings.Contains(impPath, "riverqueue/river") {
			t.Errorf("%s: HTTP interface must not import DB/queue driver %q", file, impPath)
		}
	}
}
