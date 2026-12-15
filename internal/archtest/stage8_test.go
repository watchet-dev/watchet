package archtest

import (
	"go/build/constraint"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// usesTag reports whether a build constraint names tag anywhere, whatever the operators around it.
func usesTag(expr constraint.Expr, tag string) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return e.Tag == tag
	case *constraint.NotExpr:
		return usesTag(e.X, tag)
	case *constraint.AndExpr:
		return usesTag(e.X, tag) || usesTag(e.Y, tag)
	case *constraint.OrExpr:
		return usesTag(e.X, tag) || usesTag(e.Y, tag)
	}
	return false
}

func TestS8_HUB_1_NoAgentsBuildTag(t *testing.T) {
	expr, err := constraint.Parse("//go:build linux && !agents")
	if err != nil || !usesTag(expr, "agents") {
		t.Fatalf("fixture constraint not detected: %v", err)
	}
	tree := os.DirFS(root)
	err = fs.WalkDir(tree, ".", func(file string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if item.IsDir() {
			if strings.HasPrefix(item.Name(), ".") && file != "." || item.Name() == "node_modules" || file == "dist" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(file, ".go") {
			return nil
		}
		source, err := fs.ReadFile(tree, file)
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(source)) {
			line = strings.TrimSpace(line)
			if !constraint.IsGoBuild(line) {
				continue
			}
			expr, err := constraint.Parse(line)
			if err != nil {
				return err
			}
			if usesTag(expr, "agents") {
				t.Errorf("%s: build tag agents is gone (S8-HUB-1)", file)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
