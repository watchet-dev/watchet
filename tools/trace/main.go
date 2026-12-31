// Command trace verifies requirement coverage and relative documentation links.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

const idPattern = `S[0-9]+[-_](?:[A-Z]{2,}[-_][0-9]+|A[0-9]+|[0-9]+)`

var (
	idRE         = regexp.MustCompile(idPattern)
	definitionRE = regexp.MustCompile(`^\s*[-*+]\s+\*\*(` + idPattern + `)\*\*`)
	tagRE        = regexp.MustCompile(`\x60?\[(pi|manual|review|out)\](?:\x60?\.?\s*$|\x60[.;]\s)`)
)

type options struct {
	results, prefixes, except []string
	release                   bool
}

type requirementDefinition struct {
	location, tag string
}

type traceReport struct {
	out    io.Writer
	failed bool
}

func (r *traceReport) problem(format string, args ...any) {
	r.failed = true
	r.line(format, args...)
}

func (r *traceReport) line(format string, args ...any) {
	_, _ = fmt.Fprintf(r.out, format+"\n", args...)
}

func main() {
	results := flag.String("results", "", "comma-separated go test -json files")
	prefix := flag.String("prefix", "", "comma-separated requirement ID prefixes")
	except := flag.String("except", "", "comma-separated requirement IDs whose tests these results do not cover")
	release := flag.Bool("release", false, "require Pi and manual evidence")
	flag.Parse()
	opts := options{results: list(*results), prefixes: strings.Split(*prefix, ","), except: list(*except), release: *release}
	if err := run(os.DirFS("."), opts, os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(tree fs.FS, opts options, out io.Writer) error {
	report := traceReport{out: out}
	docs, err := readDocs(tree)
	if err != nil {
		return err
	}
	definitions, refs, evidence := scanRequirements(docs, &report)
	passed, failed, err := testResults(tree, opts.results, refs)
	if err != nil {
		return err
	}
	for _, id := range sortedKeys(refs) {
		if _, ok := definitions[id]; !ok {
			report.problem("%s: undefined %s", refs[id], id)
		}
	}
	for _, id := range opts.except {
		if _, ok := definitions[id]; !ok {
			report.problem("-except: undefined %s", id)
		}
	}
	for _, id := range sortedKeys(definitions) {
		if len(opts.prefixes) > 0 && !slices.ContainsFunc(opts.prefixes, func(prefix string) bool {
			return matchesID(id, prefix)
		}) {
			continue
		}
		d := definitions[id]
		switch d.tag {
		case "out":
		case "review":
			report.line("%s review (%s)", id, d.location)
		case "pi", "manual":
			if evidence[id] {
				report.line("%s evidenced", id)
			} else if opts.release {
				report.problem("%s pending [%s]", id, d.tag)
			} else {
				report.line("%s pending [%s]", id, d.tag)
			}
		default:
			switch {
			case failed[id]:
				report.problem("%s failed or skipped", id)
			case !passed[id] && slices.Contains(opts.except, id):
				report.line("%s not tested here (%s)", id, d.location)
			case !passed[id]:
				report.problem("%s uncovered (%s)", id, d.location)
			case slices.Contains(opts.except, id):
				report.problem("%s passed, but -except says it is not tested here", id)
			default:
				report.line("%s passed", id)
			}
		}
	}
	checkLinks(tree, docs, &report)
	if report.failed {
		return errors.New("trace failed")
	}
	return nil
}

// list splits a comma-separated flag; an empty one is no items.
func list(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}

func matchesID(id, selector string) bool {
	if selector != "" && idRE.FindString(selector) == selector {
		return id == selector
	}
	return strings.HasPrefix(id, selector)
}

func scanRequirements(docs map[string]string, report *traceReport) (map[string]requirementDefinition, map[string]string, map[string]bool) {
	definitions := make(map[string]requirementDefinition)
	refs := make(map[string]string)
	evidence := make(map[string]bool)
	for _, file := range sortedKeys(docs) {
		if !strings.HasPrefix(file, "docs/spec/impl/") && !strings.HasPrefix(file, "docs/evidence/") {
			continue
		}
		isEvidence := strings.HasPrefix(file, "docs/evidence/")
		section := ""
		fenced := false
		current := ""
		for i, line := range strings.Split(docs[file], "\n") {
			loc := fmt.Sprintf("%s:%d", file, i+1)
			for _, id := range ids(line) {
				refs[id] = loc
			}
			if isEvidence {
				if strings.HasPrefix(line, "## ") {
					section = strings.TrimSpace(strings.TrimPrefix(line, "## "))
				}
				if id, ok := evidenceRow(section, line); ok {
					evidence[id] = true
				}
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				fenced = !fenced
				current = ""
			}
			if fenced {
				continue
			}
			if m := definitionRE.FindStringSubmatch(line); m != nil {
				current = normalize(m[1])
				if prev, ok := definitions[current]; ok {
					report.problem("%s: duplicate %s (first defined at %s)", loc, current, prev.location)
				}
				definitions[current] = requirementDefinition{location: loc}
			} else if !strings.HasPrefix(line, "  ") || strings.TrimSpace(line) == "" {
				current = ""
			}
			if current != "" {
				if m := tagRE.FindStringSubmatch(line); m != nil {
					d := definitions[current]
					d.tag = m[1]
					definitions[current] = d
				}
			}
		}
	}
	return definitions, refs, evidence
}

func evidenceRow(section, line string) (string, bool) {
	resultIndex := 0
	switch section {
	case "Pi measurements":
		resultIndex = 3
	case "Manual checks":
		resultIndex = 2
	default:
		return "", false
	}
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "|") {
		return "", false
	}
	fields := strings.Split(strings.Trim(line, "|"), "|")
	if len(fields) != resultIndex+3 {
		return "", false
	}
	id := strings.TrimSpace(fields[0])
	if idRE.FindString(id) != id || id == "" {
		return "", false
	}
	_, dateErr := time.Parse(time.DateOnly, strings.TrimSpace(fields[resultIndex+1]))
	return normalize(id), dateErr == nil && strings.TrimSpace(fields[resultIndex]) != "" && strings.TrimSpace(fields[resultIndex+2]) != ""
}

func normalize(id string) string {
	return strings.ReplaceAll(id, "_", "-")
}

func ids(s string) []string {
	found := idRE.FindAllString(s, -1)
	for i := range found {
		found[i] = normalize(found[i])
	}
	return found
}

type testEvent struct {
	Action, Package, Test string
}

func testResults(tree fs.FS, files []string, refs map[string]string) (passed, failed map[string]bool, err error) {
	passed, failed = make(map[string]bool), make(map[string]bool)
	for _, file := range files {
		if err := scanResults(tree, file, func(e testEvent) {
			for _, id := range ids(e.Test) {
				refs[id] = e.Package + "/" + e.Test
				switch e.Action {
				case "pass":
					passed[id] = true
				case "fail", "skip":
					failed[id] = true
				}
			}
		}); err != nil {
			return nil, nil, err
		}
	}
	return passed, failed, nil
}

func scanResults(tree fs.FS, file string, consume func(testEvent)) error {
	input, err := tree.Open(file)
	if err != nil {
		return err
	}
	defer input.Close()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 16<<20)
	for scanner.Scan() {
		var event testEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		consume(event)
	}
	return scanner.Err()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
