package lifecycle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDisabledServiceSkipsProvisioningEvenWithoutSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte("config settings 'settings'\n option enabled '0'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := ApplyAndReloadIfChanged(Options{UCIPath: path})
	if err != nil || !result.Disabled || result.Changed {
		t.Fatalf("apply returned %+v, %v", result, err)
	}
	if p, hash, err := compileEnginePlan(path); p != nil || hash != "" || err != nil {
		t.Fatalf("plan %v, hash %q, err %v", p, hash, err)
	}
	if _, err := Apply(Options{UCIPath: path, DryRun: true}); err == nil {
		t.Fatal("explicit validation must still report a missing section")
	}
}
