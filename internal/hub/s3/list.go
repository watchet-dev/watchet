package s3

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"time"
)

// Listed is one current object of a listing.
type Listed struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// Version is one version or delete marker of a key; a key's entries come newest first.
type Version struct {
	Key          string
	VersionID    string
	Latest       bool
	DeleteMarker bool
	Size         int64
	LastModified time.Time
}

type listResult struct {
	Truncated bool   `xml:"IsTruncated"`
	Next      string `xml:"NextContinuationToken"`
	Contents  []struct {
		Key          string    `xml:"Key"`
		Size         int64     `xml:"Size"`
		LastModified time.Time `xml:"LastModified"`
	} `xml:"Contents"`
}

// List visits every current object under prefix, a page at a time (ListObjectsV2).
func (c *Client) List(ctx context.Context, prefix string, visit func(Listed) error) error {
	token := ""
	for {
		query := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			query.Set("continuation-token", token)
		}
		var page listResult
		if _, err := c.call(ctx, request{method: http.MethodGet, query: query}, &page); err != nil {
			return err
		}
		for _, item := range page.Contents {
			if err := visit(Listed{Key: item.Key, Size: item.Size, LastModified: item.LastModified}); err != nil {
				return err
			}
		}
		if !page.Truncated {
			return nil
		}
		if page.Next == "" || page.Next == token {
			return errors.New("s3: truncated listing without a continuation token")
		}
		token = page.Next
	}
}

type versionEntry struct {
	XMLName      xml.Name
	Key          string    `xml:"Key"`
	VersionID    string    `xml:"VersionId"`
	Latest       bool      `xml:"IsLatest"`
	Size         int64     `xml:"Size"`
	LastModified time.Time `xml:"LastModified"`
}

type versionsResult struct {
	Truncated     bool           `xml:"IsTruncated"`
	NextKey       string         `xml:"NextKeyMarker"`
	NextVersionID string         `xml:"NextVersionIdMarker"`
	Entries       []versionEntry `xml:",any"`
}

// ListVersions visits every version and delete marker under prefix in the order S3 returns them: by key, and within
// a key newest first (ListObjectVersions).
func (c *Client) ListVersions(ctx context.Context, prefix string, visit func(Version) error) error {
	key, version := "", ""
	for {
		query := url.Values{"versions": {""}, "prefix": {prefix}}
		if key != "" {
			query.Set("key-marker", key)
			query.Set("version-id-marker", version)
		}
		var page versionsResult
		if _, err := c.call(ctx, request{method: http.MethodGet, query: query}, &page); err != nil {
			return err
		}
		for _, entry := range page.Entries {
			marker := entry.XMLName.Local == "DeleteMarker"
			if !marker && entry.XMLName.Local != "Version" {
				continue
			}
			if err := visit(Version{
				Key: entry.Key, VersionID: entry.VersionID, Latest: entry.Latest, DeleteMarker: marker,
				Size: entry.Size, LastModified: entry.LastModified,
			}); err != nil {
				return err
			}
		}
		if !page.Truncated {
			return nil
		}
		if page.NextKey == "" || page.NextKey == key && page.NextVersionID == version {
			return errors.New("s3: truncated version listing without a marker")
		}
		key, version = page.NextKey, page.NextVersionID
	}
}

// Versioning is the bucket's versioning status: "Enabled", "Suspended" or "" (never enabled).
func (c *Client) Versioning(ctx context.Context) (string, error) {
	var answer struct {
		Status string `xml:"Status"`
	}
	_, err := c.call(ctx, request{method: http.MethodGet, query: url.Values{"versioning": {""}}}, &answer)
	return answer.Status, err
}

// LockConfig is the bucket's Object Lock configuration; Mode and Days come from its default rule, if any.
type LockConfig struct {
	Enabled bool
	Mode    string
	Days    int
}

// ObjectLock reads the bucket's Object Lock configuration; a bucket without one reports Enabled false.
func (c *Client) ObjectLock(ctx context.Context) (LockConfig, error) {
	var answer struct {
		Enabled string `xml:"ObjectLockEnabled"`
		Rule    struct {
			Mode  string `xml:"DefaultRetention>Mode"`
			Days  int    `xml:"DefaultRetention>Days"`
			Years int    `xml:"DefaultRetention>Years"`
		} `xml:"Rule"`
	}
	_, err := c.call(ctx, request{method: http.MethodGet, query: url.Values{"object-lock": {""}}}, &answer)
	if err != nil {
		var failure *Error
		if errors.As(err, &failure) && (failure.Status == http.StatusNotFound || failure.Code == "ObjectLockConfigurationNotFoundError") {
			return LockConfig{}, nil
		}
		return LockConfig{}, err
	}
	days := answer.Rule.Days + 365*answer.Rule.Years
	return LockConfig{Enabled: answer.Enabled == "Enabled", Mode: answer.Rule.Mode, Days: days}, nil
}

// Retain sets the retention of one version (PutObjectRetention); S3 accepts only a later date in COMPLIANCE mode.
func (c *Client) Retain(ctx context.Context, key, version string, lock Lock) error {
	body, err := xmlBody(struct {
		XMLName xml.Name `xml:"Retention"`
		XMLNS   string   `xml:"xmlns,attr"`
		Mode    string   `xml:"Mode"`
		Until   string   `xml:"RetainUntilDate"`
	}{XMLNS: "http://s3.amazonaws.com/doc/2006-03-01/", Mode: lock.Mode, Until: lock.Until.UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	query := url.Values{"retention": {""}}
	if version != "" {
		query.Set("versionId", version)
	}
	digest := NewMD5()
	digest.Write(body)
	header := http.Header{}
	header.Set("Content-Md5", base64.StdEncoding.EncodeToString(digest.Sum(nil)))
	_, err = c.call(ctx, request{
		method: http.MethodPut, key: key, query: query, header: header,
		body: bytes.NewReader(body), size: int64(len(body)), payload: PayloadHash(body),
	}, nil)
	return err
}
