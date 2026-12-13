package lanipv6

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

const BackupPath = "/etc/hybrid-failover/lan-ipv6.bak"

func settings(path string) *uci.Section {
	if path == "" {
		path = paths.UCIConfig
	}
	pkg, _ := uci.Load(path)
	return pkg.Section("settings")
}

func ShouldDisable(path string) bool {
	return settings(path).GetBool("disable_lan_ipv6", true)
}

func ApplyFromUCI(path string) error {
	s := settings(path)
	return apply(s, s.GetBool("disable_lan_ipv6", true))
}

func Configure() error { return apply(settings(""), true) }
func Restore() error   { return apply(nil, false) }

// Keep the logical network as well as the section name. Anonymous DHCP
// indices change when a user adds, deletes or moves an unrelated pool.
type target struct {
	Network string
	Pool    string
	Values  map[string]uci.Value
}

var dhcpKeys = []string{"dhcpv6", "ra", "ra_slaac", "ra_flags"}

func pools(dhcp *uci.Package, name string) []*uci.Section {
	var result []*uci.Section
	for _, id := range dhcp.SectionNamesOrdered("dhcp") {
		s := dhcp.Section(id)
		if s.Get("interface", id) == name {
			result = append(result, s)
		}
	}
	return result
}

func poolID(s *uci.Section) string {
	if strings.HasPrefix(s.Name, "@") {
		return "@dhcp"
	}
	return s.Name
}

// plan reconciles the saved targets with the current source list. Restore
// networks removed from the list, retaining the first backup on reapply.
func plan(network, dhcp *uci.Package, selected []*uci.Section, saved []target) (uci.Changes, []target, error) {
	var changes uci.Changes
	var next []target
	for _, n := range selected {
		saved = append(saved, target{Network: n.Name})
		for _, pool := range pools(dhcp, n.Name) {
			saved = append(saved, target{Network: n.Name, Pool: poolID(pool)})
		}
	}
	seen := make(map[[2]string]bool)
	for _, t := range saved {
		id := [2]string{t.Network, t.Pool}
		if seen[id] {
			continue
		}
		seen[id] = true
		section := network.Section(t.Network)
		if section == nil || section.Type != "interface" {
			continue
		}
		pkg, keys := "network", []string{"ipv6"}
		if t.Pool != "" {
			pkg, keys = "dhcp", dhcpKeys
			section = nil
			for _, p := range pools(dhcp, t.Network) {
				if poolID(p) == t.Pool {
					if section != nil {
						return nil, nil, fmt.Errorf("multiple anonymous dhcp sections for %s, give each a name", t.Network)
					}
					section = p
				}
			}
			if section == nil {
				continue
			}
		}
		disable := slices.ContainsFunc(selected, func(s *uci.Section) bool { return s.Name == t.Network })
		if t.Values == nil {
			t.Values = make(map[string]uci.Value)
		}
		for _, key := range keys {
			current := section.Value(key)
			want, backed := t.Values[key]
			if disable {
				switch key {
				case "ipv6":
					want = uci.Value{Text: "0"}
				case "dhcpv6", "ra":
					if current.Text == "" && len(current.List) == 0 {
						continue
					}
					want = uci.Value{Text: "disabled"}
				default:
					want = uci.Value{}
				}
			} else if !backed {
				continue
			}
			count := len(changes)
			changes.Set(pkg, section, key, want)
			if disable && !backed && len(changes) != count {
				t.Values[key] = current
			}
		}
		if disable && len(t.Values) != 0 {
			next = append(next, t)
		}
	}
	return changes, next, nil
}

func apply(s *uci.Section, disable bool) error {
	return uci.WithConfigLock(func() error {
		raw, err := os.ReadFile(BackupPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if !disable && raw == nil {
			return nil
		}
		var saved []target
		if raw != nil {
			saved, err = decodeBackup(raw)
			if err != nil {
				return fmt.Errorf("read %s: %w", BackupPath, err)
			}
		}
		network, err := uci.Export("network")
		if err != nil {
			return err
		}
		var selected []*uci.Section
		if disable {
			fw, _ := uci.Load("/etc/config/firewall")
			selected = uci.LANInterfaces(s, network, fw)
			if len(selected) == 0 {
				log.Print("lan ipv6: no matching LAN, check source_network_interfaces")
			}
		}
		var dhcp *uci.Package
		if _, err := os.Stat("/etc/config/dhcp"); !errors.Is(err, os.ErrNotExist) {
			dhcp, err = uci.Export("dhcp")
			if err != nil {
				return err
			}
		}
		pending := slices.Clone(saved)
		for i := range pending {
			pending[i].Values = maps.Clone(saved[i].Values)
		}
		changes, next, err := plan(network, dhcp, selected, pending)
		if err != nil {
			return err
		}
		var restart func() error
		for _, c := range changes {
			if strings.HasPrefix(c.Key, "dhcp.") {
				restart = restartODHCPD
				break
			}
		}
		// Keep both old and new originals until every commit succeeds.
		for _, t := range next {
			if !slices.ContainsFunc(saved, func(old target) bool { return old.Network == t.Network && old.Pool == t.Pool }) {
				pending = append(pending, t)
			}
		}
		backup, err := save(pending, raw)
		if err != nil {
			return err
		}
		if err := changes.Apply(restart); err != nil {
			var rollback *uci.RollbackError
			if !errors.As(err, &rollback) && string(backup) != string(raw) {
				_, saveErr := save(saved, backup)
				return errors.Join(err, saveErr)
			}
			return err
		}
		_, err = save(next, backup)
		return err
	})
}

func restartODHCPD() error {
	const service = "/etc/init.d/odhcpd"
	if _, err := os.Stat(service); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if out, err := exec.Command(service, "restart").CombinedOutput(); err != nil {
		return fmt.Errorf("odhcpd restart: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func save(targets []target, previous []byte) ([]byte, error) {
	if len(targets) == 0 {
		if previous != nil {
			return nil, os.Remove(BackupPath)
		}
		return nil, nil
	}
	data, err := json.Marshal(targets)
	if err != nil || string(data) == string(previous) {
		return previous, err
	}
	dir := filepath.Dir(BackupPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".lan-ipv6-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	return data, os.Rename(f.Name(), BackupPath)
}

func decodeBackup(raw []byte) ([]target, error) {
	var saved []target
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		err := json.Unmarshal(raw, &saved)
		return saved, err
	}
	// Releases up to 1.7.93 saved fixed keys and repeated list entries.
	vals, err := parseBackup(string(raw))
	if err != nil {
		return nil, err
	}
	if v, ok := vals["network.lan.ipv6"]; ok {
		saved = append(saved, target{"lan", "", map[string]uci.Value{"ipv6": {Text: v}}})
	}
	pool := target{"lan", "lan", make(map[string]uci.Value)}
	for _, key := range dhcpKeys {
		if v, ok := vals["dhcp.lan."+key]; ok {
			if key == "ra_flags" {
				pool.Values[key] = uci.Value{List: strings.Fields(v)}
			} else {
				pool.Values[key] = uci.Value{Text: v}
			}
		}
	}
	if len(pool.Values) > 0 {
		saved = append(saved, pool)
	}
	if len(saved) == 0 {
		return nil, fmt.Errorf("unrecognized IPv6 backup")
	}
	return saved, nil
}

func parseBackup(raw string) (map[string]string, error) {
	lists := make(map[string][]string)
	vals := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "list.") {
			rest := strings.TrimPrefix(line, "list.")
			key, val, ok := strings.Cut(rest, "=")
			if !ok {
				return nil, fmt.Errorf("lan-ipv6 backup: bad list line %q", line)
			}
			lists[key] = append(lists[key], val)
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("lan-ipv6 backup: bad line %q", line)
		}
		vals[key] = val
	}
	for k, items := range lists {
		vals[k] = strings.Join(items, "\t")
	}
	return vals, nil
}
