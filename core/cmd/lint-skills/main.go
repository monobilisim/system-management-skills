// Command lint-skills checks the skills of one category.
//
// Usage:
//
//	lint-skills [-full <full binary>] [-ro <ro binary>] <category dir>
//
// Checks:
//
//   - every skills/*/SKILL.md and skills-write/*/SKILL.md has front matter with name and
//     description, the name equals its folder, and names are unique;
//   - no skill in skills/ (shipped with the `-ro` variant) names a write tool. Write tools are
//     the tools the full binary marks readOnlyHint false, and the tools of upstream's catalog
//     (upstream/tool-catalog.txt) whose name ends in a write verb;
//   - with -ro: every known tool a skill in skills/ names exists in the `-ro` binary.
//
// A skill that names a write tool only to say it is never called is listed in lint-allow.txt
// of the category: one line per case, "<skill> <tool> <reason>".
package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/monobilisim/system-management-skills/core/internal/toollist"
)

// writeVerbs end the names of catalog tools that change state.
var writeVerbs = []string{
	"create", "update", "delete", "massadd", "massupdate", "massremove", "acknowledge",
	"import", "execute", "push", "copy", "unlink", "enable", "disable", "login", "logout",
	"confirm", "prepare", "set", "add", "remove", "restart", "start", "stop", "reload",
	"recycle", "scale", "drain", "cordon", "uncordon", "prune", "pull", "unlock", "publish",
	"install",
}

type skill struct {
	dir, folder, file string
	name, description string
	body              string
}

func main() {
	fullBin := flag.String("full", "", "full variant binary: its write tools must not appear in skills/")
	roBin := flag.String("ro", "", "-ro variant binary: every known tool named in skills/ must exist in it")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: lint-skills [-full bin] [-ro bin] <category dir>")
		os.Exit(2)
	}
	dir := flag.Arg(0)
	var problems []string
	report := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }

	skills, err := readSkills(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lint-skills:", err)
		os.Exit(1)
	}
	seen := map[string]string{}
	for _, s := range skills {
		switch {
		case s.name == "":
			report("%s: front matter has no name", s.file)
		case s.name != s.folder:
			report("%s: name %q differs from its folder %q", s.file, s.name, s.folder)
		}
		if s.description == "" {
			report("%s: front matter has no description", s.file)
		}
		if other, dup := seen[s.name]; dup && s.name != "" {
			report("%s: name %q is also used by %s", s.file, s.name, other)
		}
		seen[s.name] = s.file
	}

	known := map[string]bool{}
	write := map[string]bool{}
	if catalog, err := readLines(filepath.Join(dir, "upstream", "tool-catalog.txt")); err == nil {
		for _, name := range catalog {
			known[name] = true
			if endsInWriteVerb(name) {
				write[name] = true
			}
		}
	} else if !os.IsNotExist(err) {
		report("upstream/tool-catalog.txt: %v", err)
	}
	if *fullBin != "" {
		res, err := toollist.List(*fullBin)
		if err != nil {
			report("%v", err)
		} else {
			for _, t := range res.Tools {
				known[t.Name] = true
				if !toollist.ReadOnly(t) {
					write[t.Name] = true
				}
			}
		}
	}
	var roTools map[string]bool
	if *roBin != "" {
		res, err := toollist.List(*roBin)
		if err != nil {
			report("%v", err)
		} else {
			roTools = map[string]bool{}
			for _, t := range res.Tools {
				known[t.Name] = true
				roTools[t.Name] = true
			}
		}
	}

	allowed, err := readAllow(filepath.Join(dir, "lint-allow.txt"))
	if err != nil {
		report("lint-allow.txt: %v", err)
	}
	for _, s := range skills {
		if s.dir != "skills" {
			continue
		}
		for _, tool := range codeSpans(s.body) {
			if write[tool] && !allowed[s.name+" "+tool] {
				report("%s: names write tool %s, but skills/ ships with the -ro variant; move the skill to skills-write/", s.file, tool)
			}
			if roTools != nil && known[tool] && !write[tool] && !roTools[tool] {
				report("%s: names %s, which the -ro server does not have", s.file, tool)
			}
		}
	}

	if len(problems) > 0 {
		slices.Sort(problems)
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "lint-skills:", p)
		}
		os.Exit(1)
	}
	fmt.Printf("lint-skills: %s: %d skills ok\n", dir, len(skills))
}

func endsInWriteVerb(name string) bool {
	i := strings.LastIndexByte(name, '_')
	return i >= 0 && slices.Contains(writeVerbs, name[i+1:])
}

func readSkills(dir string) ([]skill, error) {
	var out []skill
	for _, sub := range []string{"skills", "skills-write"} {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			file := filepath.Join(dir, sub, e.Name(), "SKILL.md")
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			s := skill{dir: sub, folder: e.Name(), file: file}
			s.name, s.description, s.body = frontMatter(string(b))
			out = append(out, s)
		}
	}
	return out, nil
}

// frontMatter reads name and description from the block between the first two "---" lines.
func frontMatter(text string) (name, description, body string) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", text
	}
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "---" {
			return name, description, strings.Join(lines[i+1:], "\n")
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "name":
			name = value
		case "description":
			description = value
		}
	}
	return "", "", text
}

// codeSpans returns the identifiers written as inline code: `host_get`.
func codeSpans(body string) []string {
	var out []string
	parts := strings.Split(body, "`")
	for i := 1; i < len(parts); i += 2 {
		span := parts[i]
		if span != "" && strings.Trim(span, "abcdefghijklmnopqrstuvwxyz0123456789_") == "" {
			out = append(out, span)
		}
	}
	return out
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out, sc.Err()
}

// readAllow reads "<skill> <tool> <reason>" lines. A missing file allows nothing.
func readAllow(path string) (map[string]bool, error) {
	lines, err := readLines(path)
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			return nil, fmt.Errorf("line %q: want \"<skill> <tool> <reason>\"", line)
		}
		out[fields[0]+" "+fields[1]] = true
	}
	return out, nil
}
