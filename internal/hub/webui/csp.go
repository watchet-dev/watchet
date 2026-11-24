package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"slices"
	"strings"
)

// Tokenize the HTML constructs needed by the built shell. In particular,
// comments and quoted attributes can contain text that looks like a tag.
var (
	htmlTags  = regexp.MustCompile(`(?is)<!--.*?(?:-->|$)|<(script|style|textarea|title|xmp|iframe|noembed|noframes|plaintext|[a-z][a-z0-9:-]*)([\t\n\f\r /](?:[^>"']|"[^"]*"|'[^']*')*)?>`)
	htmlAttrs = regexp.MustCompile(`(?i)([^\t\n\f\r /=>"'<>]+)(?:[\t\n\f\r ]*=[\t\n\f\r ]*(?:"[^"]*"|'[^']*'|[^\t\n\f\r >]+))?`)
	rawEnd    = regexp.MustCompile(`(?i)</(script|style|textarea|title|xmp|iframe|noembed|noframes)(?:[\t\n\f\r /][^>]*)?>`)
)

func inlineScriptHashes(html string) []string {
	var hashes []string
	for {
		tag := htmlTags.FindStringSubmatchIndex(html)
		if tag == nil {
			return hashes
		}
		if tag[2] < 0 {
			html = html[tag[1]:]
			continue
		}
		name := strings.ToLower(html[tag[2]:tag[3]])
		attrs := ""
		if tag[4] >= 0 {
			attrs = html[tag[4]:tag[5]]
		}
		html = html[tag[1]:]
		switch name {
		case "plaintext":
			return hashes
		case "script", "style", "textarea", "title", "xmp", "iframe", "noembed", "noframes":
			body, rest := rawText(html, name)
			html = rest
			if name == "script" && !hasSource(attrs) {
				digest := sha256.Sum256([]byte(body))
				hash := "'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'"
				if !slices.Contains(hashes, hash) {
					hashes = append(hashes, hash)
				}
			}
		}
	}
}

func hasSource(attrs string) bool {
	for _, attr := range htmlAttrs.FindAllStringSubmatch(attrs, -1) {
		if strings.EqualFold(attr[1], "src") {
			return true
		}
	}
	return false
}

func rawText(html, name string) (string, string) {
	for offset := 0; offset < len(html); {
		end := rawEnd.FindStringSubmatchIndex(html[offset:])
		if end == nil {
			break
		}
		if strings.EqualFold(html[offset+end[2]:offset+end[3]], name) {
			return html[:offset+end[0]], html[offset+end[1]:]
		}
		offset += end[1]
	}
	return html, ""
}
