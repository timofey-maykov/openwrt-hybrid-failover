package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMonitorServiceTransitions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	var m serviceMonitor
	var events []string
	fail := false
	start := func(initial bool) error {
		if initial {
			events = append(events, "boot")
		} else {
			events = append(events, "resume")
		}
		if fail {
			return errors.New("start failed")
		}
		return nil
	}
	stop := func() error { events = append(events, "stop"); return nil }
	commit := func(flag string) {
		t.Helper()
		text := "config settings 'settings'\n" + flag + "\nconfig section 'main'\n option enabled '0'\n"
		if err := os.WriteFile(path+".new", []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
		if err := m.reconcile(path, start, stop); (err != nil) != fail {
			t.Fatal(err)
		}
	}
	commit("")
	commit(" option enabled '1'")
	commit(" option enabled '0'")
	commit(" option enabled '0'")
	fail = true
	commit(" option enabled '1'")
	fail = false
	if err := m.reconcile(path, start, stop); err != nil {
		t.Fatal(err)
	}
	commit(" option enabled '0'")
	m = serviceMonitor{}
	if err := m.reconcile(path, start, stop); err != nil {
		t.Fatal(err)
	}
	commit("")
	want := []string{"boot", "stop", "resume", "resume", "stop", "stop", "resume"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events %v, want %v", events, want)
	}
}
