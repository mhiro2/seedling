package main

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// go install refuses a package at a version when its module's go.mod has
// replace or exclude directives, which breaks the documented
// go install github.com/mhiro2/seedling/cmd/seedling-gen@latest.
func TestGoMod_AllowsGoInstallAtVersion(t *testing.T) {
	t.Parallel()

	// Arrange
	out, err := exec.CommandContext(t.Context(), "go", "mod", "edit", "-json", "../../go.mod").Output()
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	// Act
	var mod struct {
		Module  struct{ Path string }
		Replace []any
		Exclude []any
	}
	if err := json.Unmarshal(out, &mod); err != nil {
		t.Fatalf("decode go.mod: %v", err)
	}

	// Assert
	if want := "github.com/mhiro2/seedling"; mod.Module.Path != want {
		t.Fatalf("got module %q, want %q", mod.Module.Path, want)
	}
	if len(mod.Replace) > 0 || len(mod.Exclude) > 0 {
		t.Fatalf("go.mod has replace %v and exclude %v, want none", mod.Replace, mod.Exclude)
	}
}
