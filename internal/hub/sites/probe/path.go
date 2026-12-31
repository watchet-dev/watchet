package probe

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxPathSteps   = 20
	maxIndexDigits = 6
)

var errPath = errors.New("expected a path such as data.items[0].status")

// step is one part of a path: a name in an object or an index in an array.
type step struct {
	name  string
	index int
	named bool
}

// Path leads from the top of a JSON answer to one field (S23-VAL-2).
type Path []step

// ParsePath reads names joined by dots, indexes in brackets and quoted names in brackets. It has no wildcards or filters.
func ParsePath(text string) (Path, error) {
	rest := text
	switch {
	case text == "$":
		return nil, errPath
	case strings.HasPrefix(text, "$."):
		rest = text[2:]
	case strings.HasPrefix(text, "$["):
		rest = text[1:]
	}
	var path Path
	for {
		var next step
		var ok bool
		if strings.HasPrefix(rest, "[") {
			next, rest, ok = bracketStep(rest[1:])
		} else {
			end := strings.IndexAny(rest, ".[")
			if end < 0 {
				end = len(rest)
			}
			next, rest, ok = step{name: rest[:end], named: true}, rest[end:], bareName(rest[:end])
		}
		if !ok || len(path) == maxPathSteps {
			return nil, errPath
		}
		path = append(path, next)
		switch {
		case rest == "":
			return path, nil
		case rest[0] == '.' && !strings.HasPrefix(rest, ".["):
			rest = rest[1:]
		case rest[0] != '[':
			return nil, errPath
		}
	}
}

// bracketStep reads what follows an opening bracket: an index, or a name in double or single quotes.
func bracketStep(rest string) (step, string, bool) {
	switch {
	case strings.HasPrefix(rest, `"`):
		end := 1
		for end < len(rest) && rest[end] != '"' {
			if rest[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(rest) {
			return step{}, "", false
		}
		var name string
		err := json.Unmarshal([]byte(rest[:end+1]), &name)
		rest, closed := strings.CutPrefix(rest[end+1:], "]")
		return step{name: name, named: true}, rest, closed && err == nil
	case strings.HasPrefix(rest, "'"):
		name, rest, closed := strings.Cut(rest[1:], "']")
		return step{name: name, named: true}, rest, closed && !strings.Contains(name, "'")
	default:
		digits, rest, closed := strings.Cut(rest, "]")
		index, err := strconv.Atoi(digits)
		return step{index: index}, rest, closed && err == nil && digits[0] >= '0' && len(digits) <= maxIndexDigits
	}
}

// bareName reports whether a name stands in a path without quotes.
func bareName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(r rune) bool {
		return strings.ContainsRune(`.[]"'*`, r) || unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

// String returns the one form a path is stored and named in.
func (p Path) String() string {
	var text strings.Builder
	for i, s := range p {
		switch {
		case !s.named:
			text.WriteString("[" + strconv.Itoa(s.index) + "]")
		case bareName(s.name) && (i > 0 || s.name != "$"):
			if i > 0 {
				text.WriteByte('.')
			}
			text.WriteString(s.name)
		default:
			text.WriteString("[" + quoted(s.name) + "]")
		}
	}
	return text.String()
}

func quoted(name string) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(name) // a string into memory cannot fail
	return strings.TrimSuffix(out.String(), "\n")
}

// find returns the value the path leads to as it is written in doc, which must be valid JSON, or nil when there is none.
// It passes over the document once and keeps nothing of it, whatever the number of its fields (S23-CHK-3).
func (p Path) find(doc []byte) []byte {
	return (&scan{doc: doc}).value(p)
}

// scan is a cursor in valid JSON.
type scan struct {
	doc []byte
	at  int
}

// value passes the value at the cursor and returns the part of it the path leads to. Of two fields with one name the
// last counts, as for most readers of JSON.
func (s *scan) value(p Path) []byte {
	s.space()
	start := s.at
	if len(p) == 0 {
		s.skip()
		return s.doc[start:s.at]
	}
	var found []byte
	switch open := s.doc[s.at]; {
	case open == '{' && p[0].named:
		for s.at++; s.next('}'); {
			name := s.quoted()
			s.space()
			s.at++ // the colon
			if sameName(name, p[0].name) {
				found = s.value(p[1:])
			} else {
				s.space()
				s.skip()
			}
		}
	case open == '[' && !p[0].named:
		s.at++
		for i := 0; s.next(']'); i++ {
			if i == p[0].index {
				found = s.value(p[1:])
			} else {
				s.skip()
			}
		}
	default:
		s.skip()
	}
	return found
}

// next moves to the next member of an object or an array; at its end it moves past it and returns false.
func (s *scan) next(end byte) bool {
	s.space()
	if s.doc[s.at] == ',' {
		s.at++
		s.space()
	}
	if s.doc[s.at] == end {
		s.at++
		return false
	}
	return true
}

func (s *scan) space() {
	for s.at < len(s.doc) && isSpace(s.doc[s.at]) {
		s.at++
	}
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

// skip passes one whole value.
func (s *scan) skip() {
	for depth := 0; ; {
		switch c := s.doc[s.at]; {
		case c == '"':
			s.quoted()
		case c == '{' || c == '[':
			depth++
			s.at++
		case c == '}' || c == ']':
			depth--
			s.at++
		case c == ',' || c == ':' || isSpace(c):
			s.at++
		default:
			for s.at < len(s.doc) && !isSpace(s.doc[s.at]) && s.doc[s.at] != ',' && s.doc[s.at] != ']' && s.doc[s.at] != '}' {
				s.at++
			}
		}
		if depth == 0 {
			return
		}
	}
}

// quoted passes a string and returns it with its quotes.
func (s *scan) quoted() []byte {
	start := s.at
	for s.at++; s.doc[s.at] != '"'; s.at++ {
		if s.doc[s.at] == '\\' {
			s.at++
		}
	}
	s.at++
	return s.doc[start:s.at]
}

func sameName(raw []byte, name string) bool {
	if !bytes.ContainsRune(raw, '\\') {
		return string(raw[1:len(raw)-1]) == name
	}
	var text string
	return json.Unmarshal(raw, &text) == nil && text == name
}
