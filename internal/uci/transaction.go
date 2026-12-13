package uci

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
)

// WithConfigLock serializes the monitor and CLI across read, backup and commit.
func WithConfigLock(fn func() error) error {
	f, err := os.Open("/etc/config")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return fn()
}

// Export keeps anonymous indices consistent with UCI's extended syntax.
func Export(pkg string) (*Package, error) {
	out, err := command("", "-N", "export", pkg)
	if err != nil {
		return nil, err
	}
	return Parse(out)
}

func command(dir string, args ...string) (string, error) {
	label, _, _ := strings.Cut(strings.Join(args, " "), "=")
	if dir != "" {
		args = append([]string{"-t", dir}, args...)
	}
	out, err := exec.Command("uci", args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("uci %s: %w: %s", label, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("uci %s: %w", label, err)
	}
	return string(out), nil
}

// Value preserves absent options and single-item lists across restore.
type Value struct {
	Text string   `json:"text,omitempty"`
	List []string `json:"list,omitempty"`
}

func (s *Section) Value(key string) Value {
	return Value{Text: s.Get(key, ""), List: s.GetList(key)}
}

type Change struct {
	Key           string
	Before, After Value
}

type Changes []Change

func (changes *Changes) Set(pkg string, section *Section, key string, v Value) {
	before := section.Value(key)
	if before.Text != v.Text || !slices.Equal(before.List, v.List) {
		*changes = append(*changes, Change{pkg + "." + section.Name + "." + key, before, v})
	}
}

func stage(dir string, c Change) error {
	if c.After.Text != "" {
		_, err := command(dir, "set", c.Key+"="+c.After.Text)
		return err
	}
	if c.Before.Text != "" || len(c.Before.List) > 0 {
		if _, err := command(dir, "delete", c.Key); err != nil {
			return err
		}
	}
	for _, v := range c.After.List {
		if _, err := command(dir, "add_list", c.Key+"="+v); err != nil {
			return err
		}
	}
	return nil
}

func CheckPending(pkg string) error {
	out, err := command("", "changes", pkg)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return fmt.Errorf("uci changes %s: pending edits, commit or revert them before retrying", pkg)
	}
	return nil
}

// RollbackError tells callers to retain recovery data for a retry.
type RollbackError struct{ Err error }

func (e *RollbackError) Error() string { return "rollback: " + e.Err.Error() }
func (e *RollbackError) Unwrap() error { return e.Err }

// Apply keeps uncommitted edits in a private directory. UCI still reads
// global deltas with -t, so never commit a package with pending user edits.
func (changes Changes) Apply(restart func() error) error {
	if len(changes) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp("", "hf-uci-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var packages []string
	for _, c := range changes {
		pkg, _, _ := strings.Cut(c.Key, ".")
		if !slices.Contains(packages, pkg) {
			if err := CheckPending(pkg); err != nil {
				return err
			}
			packages = append(packages, pkg)
		}
		if err := stage(dir, c); err != nil {
			return err
		}
	}
	for i, pkg := range packages {
		if err := CheckPending(pkg); err != nil {
			return errors.Join(err, changes.rollback(packages[:i]))
		}
		if _, err := command(dir, "commit", pkg); err != nil {
			return errors.Join(err, changes.rollback(packages[:i+1]))
		}
	}
	if restart != nil {
		if err := restart(); err != nil {
			return errors.Join(err, changes.rollback(packages), restart())
		}
	}
	return nil
}

func (changes Changes) rollback(packages []string) error {
	var failures []error
	for i := len(packages) - 1; i >= 0; i-- {
		if err := changes.restorePackage(packages[i]); err != nil {
			failures = append(failures, fmt.Errorf("rollback %s: %w", packages[i], err))
		}
	}
	if len(failures) > 0 {
		return &RollbackError{errors.Join(failures...)}
	}
	return nil
}

func (changes Changes) restorePackage(pkg string) error {
	if err := CheckPending(pkg); err != nil {
		return err
	}
	current, err := Export(pkg)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "hf-rollback-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	var undo Changes
	for _, c := range changes {
		p, sectionKey, _ := strings.Cut(c.Key, ".")
		if p != pkg {
			continue
		}
		name, key, _ := strings.Cut(sectionKey, ".")
		s := current.Section(name)
		if s == nil {
			return fmt.Errorf("missing section %s.%s", pkg, name)
		}
		undo.Set(pkg, s, key, c.Before)
	}
	if len(undo) == 0 {
		return nil
	}
	for _, c := range undo {
		if err := stage(dir, c); err != nil {
			return err
		}
	}
	_, err = command(dir, "commit", pkg)
	return err
}
