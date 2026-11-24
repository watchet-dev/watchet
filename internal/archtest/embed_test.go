package archtest

import (
	"io/fs"
	"testing"

	"github.com/watchet-dev/watchet/web"
)

func TestBuildIncludesPlaceholder(t *testing.T) {
	t.Parallel()
	if _, err := fs.Stat(web.Build, ".gitkeep"); err != nil {
		t.Fatal(err)
	}
}
