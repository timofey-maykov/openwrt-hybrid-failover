package uci

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type Package struct {
	Name     string
	Sections map[string]*Section
	// order holds section names as they appear in the file.
	order []string
}

type Section struct {
	Type    string
	Name    string
	Options map[string]string
	Lists   map[string][]string
}

func Load(path string) (*Package, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(string(data))
}

func Parse(text string) (*Package, error) {
	pkg := &Package{Sections: make(map[string]*Section)}
	var cur *Section

	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "config ") {
			parts := strings.Fields(line)
			if len(parts) < 2 {
				return nil, fmt.Errorf("invalid config line: %q", line)
			}
			secType := strings.Trim(parts[1], "'\"")
			var secName string
			if len(parts) >= 3 {
				secName = strings.Trim(parts[2], "'\"")
			} else {
				// Anonymous section, named the way `uci show` refers to it.
				n := 0
				for _, name := range pkg.order {
					if pkg.Sections[name].Type == secType {
						n++
					}
				}
				secName = fmt.Sprintf("@%s[%d]", secType, n)
			}
			cur = &Section{
				Type:    secType,
				Name:    secName,
				Options: make(map[string]string),
				Lists:   make(map[string][]string),
			}
			if _, dup := pkg.Sections[secName]; !dup {
				pkg.order = append(pkg.order, secName)
			}
			pkg.Sections[secName] = cur
			if pkg.Name == "" {
				pkg.Name = "hybrid-failover"
			}
			continue
		}
		if cur == nil {
			continue
		}
		if strings.HasPrefix(line, "option ") {
			key, val, cont := parseOptionStart(line)
			if key == "" {
				continue
			}
			if cont {
				val = readMultilineOption(sc, val)
			}
			cur.Options[key] = val
			continue
		}
		if strings.HasPrefix(line, "list ") {
			parts := strings.Fields(line)
			if len(parts) < 3 {
				continue
			}
			key := parts[1]
			val := strings.Trim(strings.Join(parts[2:], " "), "'\"")
			cur.Lists[key] = append(cur.Lists[key], val)
		}
	}
	return pkg, sc.Err()
}

func (p *Package) Section(name string) *Section {
	if p == nil {
		return nil
	}
	return p.Sections[name]
}

// ServiceEnabled reads the global switch. Older installations omit it.
func (p *Package) ServiceEnabled() bool {
	return p.Section("settings").GetBool("enabled", true)
}

func (s *Section) Get(key, def string) string {
	if s == nil {
		return def
	}
	if v, ok := s.Options[key]; ok {
		return v
	}
	return def
}

func (s *Section) GetBool(key string, def bool) bool {
	v := s.Get(key, "")
	if v == "" {
		return def
	}
	return v == "1" || strings.EqualFold(v, "true") || v == "yes"
}

func (s *Section) GetList(key string) []string {
	if s == nil {
		return nil
	}
	return append([]string(nil), s.Lists[key]...)
}

func (p *Package) SectionNames(typ string) []string {
	var names []string
	for name, sec := range p.Sections {
		if sec.Type == typ {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// SectionNamesOrdered returns the sections of typ in file order, for
// configs where the order means something (first binding wins).
func (p *Package) SectionNamesOrdered(typ string) []string {
	if p == nil {
		return nil
	}
	var names []string
	for _, name := range p.order {
		if sec := p.Sections[name]; sec != nil && sec.Type == typ {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		// Packages built in code have no order.
		return p.SectionNames(typ)
	}
	return names
}

func (p *Package) HasOutboundSection() bool {
	for _, sec := range p.Sections {
		if sec.Type != "section" {
			continue
		}
		if sec.Get("proxy_string", "") != "" ||
			sec.Get("interface", "") != "" ||
			sec.Get("outbound_json", "") != "" ||
			len(sec.GetList("urltest_proxy_links")) > 0 ||
			len(sec.GetList("failover_proxy_links")) > 0 {
			return true
		}
	}
	return false
}

// Exec runs uci on the router; for tests use Load/Parse instead.
func parseOptionStart(line string) (key, value string, multiline bool) {
	rest := strings.TrimPrefix(line, "option ")
	idx := strings.IndexByte(rest, ' ')
	if idx < 0 {
		return "", "", false
	}
	key = rest[:idx]
	value = strings.TrimSpace(rest[idx+1:])
	if len(value) == 0 {
		return key, "", false
	}
	quote := value[0]
	if quote != '\'' && quote != '"' {
		return key, strings.Trim(value, "'\""), false
	}
	if len(value) >= 2 && value[len(value)-1] == quote {
		return key, strings.Trim(value, "'\""), false
	}
	return key, value[1:], true
}

func readMultilineOption(sc *bufio.Scanner, first string) string {
	var b strings.Builder
	b.WriteString(first)
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasSuffix(trimmed, "'") {
			line = strings.TrimSuffix(trimmed, "'")
			if line != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(line)
			}
			break
		}
		if strings.HasSuffix(trimmed, `"`) {
			line = strings.TrimSuffix(trimmed, `"`)
			if line != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(line)
			}
			break
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	return b.String()
}

func Exec(args ...string) (string, error) {
	cmd := exec.Command("uci", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("uci %v: %w: %s", args, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
