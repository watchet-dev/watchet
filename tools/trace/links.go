package main

import (
	"errors"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	inlineLink    = regexp.MustCompile(`\]\(\s*(<[^>]+>|[^\s)]+)(?:\s+["'][^"']*["'])?\s*\)`)
	referenceLink = regexp.MustCompile(`^\s{0,3}\[[^\]]+\]:\s*(<[^>]+>|\S+)`)
	atxHeading    = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.+?)\s*#*\s*$`)
	setextHeading = regexp.MustCompile(`^\s{0,3}(?:=+|-+)\s*$`)
	inlineCode    = regexp.MustCompile("`[^`]*`")
	headingLink   = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
)

func readDocs(tree fs.FS) (map[string]string, error) {
	docs := make(map[string]string)
	add := func(file string) error {
		data, err := fs.ReadFile(tree, file)
		if err == nil {
			docs[file] = string(data)
		}
		return err
	}
	if err := add("README.md"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	err := fs.WalkDir(tree, "docs", func(file string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !item.IsDir() && strings.HasSuffix(file, ".md") {
			return add(file)
		}
		return nil
	})
	return docs, err
}

func markdownLines(markdown string, visit func(int, string)) {
	fence := ""
	for i, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		visit(i+1, line)
	}
}

func anchorSet(markdown string) map[string]bool {
	anchors := make(map[string]bool)
	previous := ""
	markdownLines(markdown, func(_ int, line string) {
		title := ""
		if m := atxHeading.FindStringSubmatch(line); m != nil {
			title = m[1]
		} else if setextHeading.MatchString(line) {
			title = previous
		}
		if title != "" {
			title = headingLink.ReplaceAllString(title, "$1")
			slug := strings.Map(func(r rune) rune {
				switch {
				case r == ' ' || r == '\t':
					return '-'
				case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
					return unicode.ToLower(r)
				default:
					return -1
				}
			}, strings.TrimSpace(title))
			unique := slug
			for n := 1; anchors[unique]; n++ {
				unique = slug + "-" + strconv.Itoa(n)
			}
			anchors[unique] = true
			previous = ""
			return
		}
		previous = strings.TrimSpace(line)
	})
	return anchors
}

func checkLinks(tree fs.FS, docs map[string]string, report *traceReport) {
	anchors := make(map[string]map[string]bool)
	for _, file := range sortedKeys(docs) {
		markdownLines(docs[file], func(lineNo int, line string) {
			line = inlineCode.ReplaceAllString(line, "")
			matches := inlineLink.FindAllStringSubmatch(line, -1)
			if m := referenceLink.FindStringSubmatch(line); m != nil {
				matches = append(matches, m)
			}
			for _, match := range matches {
				dest := strings.Trim(match[1], "<>")
				link, err := url.Parse(dest)
				if err != nil {
					report.problem("%s:%d: invalid link %s", file, lineNo, dest)
					continue
				}
				if link.IsAbs() || link.Host != "" || strings.HasPrefix(link.Path, "/") {
					continue
				}
				target := file
				if link.Path != "" {
					target = path.Join(path.Dir(file), link.Path)
					info, err := fs.Stat(tree, target)
					if err != nil {
						report.problem("%s:%d: missing file %s", file, lineNo, target)
						continue
					}
					if info.IsDir() {
						target = path.Join(target, "README.md")
					}
				}
				if link.Fragment == "" {
					continue
				}
				if anchors[target] == nil {
					body, ok := docs[target]
					if !ok {
						data, err := fs.ReadFile(tree, target)
						if err != nil {
							report.problem("%s:%d: missing file %s", file, lineNo, target)
							continue
						}
						body = string(data)
					}
					anchors[target] = anchorSet(body)
				}
				if !anchors[target][link.Fragment] {
					report.problem("%s:%d: missing heading %s#%s", file, lineNo, target, link.Fragment)
				}
			}
		})
	}
}
