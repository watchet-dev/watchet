package s3

import (
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Bounds of one listing page (S14-S3-6). S3 sends at most 1000 entries a page; 1000 keys of 1024 bytes with long
// version ids are about 2.5 MiB.
const (
	maxListAnswer   = 4 << 20
	maxListToken    = 16 << 10 // one tag, text or comment
	maxListElements = 2000     // the entries and the few fields of the page itself
	maxListDepth    = 16
)

var (
	errAnswerTooLarge = errors.New("s3: answer too large")
	errListTooLong    = errors.New("s3: listing longer than expected")
)

// listPage is one page of either listing, with only the fields the client uses.
type listPage struct {
	truncated                       bool
	token, keyMarker, versionMarker string
	entries                         []Version
}

// page requests one page and decodes its entries of the given kinds. number is the page's place in the listing.
func (c *Client) page(ctx context.Context, number int, query url.Values, kinds ...string) (listPage, error) {
	if c.maxPages > 0 && number > c.maxPages {
		return listPage{}, errListTooLong
	}
	resp, err := c.do(ctx, request{method: http.MethodGet, query: query})
	if err != nil {
		return listPage{}, err
	}
	defer resp.Body.Close()
	page, err := decodePage(ctx, resp.Body, kinds)
	if err != nil {
		return listPage{}, fmt.Errorf("s3: invalid listing: %w", err)
	}
	// What follows the document (a newline) is read, so that the connection can be used again.
	_, _ = io.CopyN(io.Discard, resp.Body, 4<<10)
	return page, nil
}

// decodePage reads the document as a stream. Raw tokens keep no stack of open elements and no namespaces, so what
// the decoder holds is one token.
func decodePage(ctx context.Context, body io.Reader, kinds []string) (listPage, error) {
	var page listPage
	open := make([]string, 0, maxListDepth)
	var text []byte
	elements, inEntry := 0, false
	source := &tokenReader{r: bufio.NewReader(body), answer: maxListAnswer}
	decoder := xml.NewDecoder(source)
	for {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		source.token = maxListToken
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return page, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			if len(open) == maxListDepth {
				return page, errors.New("elements nested too deep")
			}
			name := token.Name.Local
			open = append(open, name)
			text = text[:0]
			if len(open) != 2 {
				continue
			}
			if elements++; elements > maxListElements {
				return page, errListTooLong
			}
			if inEntry = slices.Contains(kinds, name); inEntry {
				page.entries = append(page.entries, Version{DeleteMarker: name == "DeleteMarker"})
			}
		case xml.CharData:
			if len(open) == 2 || len(open) == 3 {
				text = append(text, token...)
			}
		case xml.EndElement:
			depth := len(open)
			if depth == 0 || open[depth-1] != token.Name.Local {
				return page, errors.New("elements do not match")
			}
			switch {
			case depth == 2 && !inEntry:
				err = page.set(token.Name.Local, text)
			case depth == 3 && inEntry:
				err = page.entries[len(page.entries)-1].set(token.Name.Local, text)
			}
			if err != nil {
				return page, err
			}
			text = text[:0]
			if open = open[:depth-1]; depth == 1 {
				return page, nil
			}
		}
	}
}

func (p *listPage) set(name string, text []byte) (err error) {
	switch name {
	case "IsTruncated":
		p.truncated, err = parseBool(text)
	case "NextContinuationToken":
		p.token = string(text)
	case "NextKeyMarker":
		p.keyMarker = string(text)
	case "NextVersionIdMarker":
		p.versionMarker = string(text)
	}
	return err
}

func (v *Version) set(name string, text []byte) (err error) {
	switch name {
	case "Key":
		v.Key = string(text)
	case "VersionId":
		v.VersionID = string(text)
	case "IsLatest":
		v.Latest, err = parseBool(text)
	case "Size":
		if value := strings.TrimSpace(string(text)); value != "" {
			v.Size, err = strconv.ParseInt(value, 10, 64)
		}
	case "LastModified":
		var at time.Time
		err = at.UnmarshalText(text)
		v.LastModified = at
	}
	return err
}

func parseBool(text []byte) (bool, error) {
	value := strings.TrimSpace(string(text))
	if value == "" {
		return false, nil
	}
	return strconv.ParseBool(value)
}

// tokenReader feeds the decoder byte by byte and ends it once the answer or one of its tokens is too large.
type tokenReader struct {
	r             *bufio.Reader
	answer, token int // bytes left
}

func (t *tokenReader) ReadByte() (byte, error) {
	b, err := t.r.ReadByte()
	if err != nil {
		return 0, err
	}
	if t.answer == 0 || t.token == 0 {
		return 0, errAnswerTooLarge
	}
	t.answer--
	t.token--
	return b, nil
}

// Read is there for xml.NewDecoder, which uses ReadByte when it can.
func (t *tokenReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b, err := t.ReadByte()
	if err != nil {
		return 0, err
	}
	p[0] = b
	return 1, nil
}
