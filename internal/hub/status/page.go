// Package status keeps the public status pages of workspaces (Stage 21): their settings, their blocks and the
// snapshot a visitor gets. It knows no feature package: the owner of each kind of object registers a Source.
package status

import (
	"crypto/rand"
	"encoding/base32"
	"regexp"
	"slices"
	"strings"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

// The kinds of objects a block shows (S21-BLK-1).
const (
	Site         = "site"
	Heartbeat    = "heartbeat"
	Server       = "server"
	BackupJob    = "backup_job"
	ErrorProject = "error_project"
)

const (
	maxItems = 100
	maxIntro = 500
	maxName  = 80
)

var (
	kinds = []string{Site, Heartbeat, Server, BackupJob, ErrorProject}
	// Metrics are the values a server's block may show, in percent (S21-BLK-4).
	Metrics = []string{"cpu", "memory", "disk"}

	validSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)
)

// Item is a block: one object of the workspace. Name is the object's own name, for the team only.
type Item struct {
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	PublicName string   `json:"public_name"`
	Metrics    []string `json:"metrics"`
	Name       string   `json:"name,omitempty"`
}

// Page is a status page as the team edits it.
type Page struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Intro         string `json:"intro"`
	Lang          string `json:"lang"`
	TimeZone      string `json:"time_zone"`
	Enabled       bool   `json:"enabled"`
	Indexed       bool   `json:"indexed"`
	HideIncidents bool   `json:"hide_incidents"`
	Items         []Item `json:"items"`
	Created       int64  `json:"created"`
	Updated       int64  `json:"updated"`

	workspace string
	rid       *string
}

// Input is the body of a create or an edit; an empty slug asks for a random one.
type Input struct {
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	Intro         string `json:"intro"`
	Lang          string `json:"lang"`
	TimeZone      string `json:"time_zone"`
	Enabled       bool   `json:"enabled"`
	Indexed       bool   `json:"indexed"`
	HideIncidents bool   `json:"hide_incidents"`
	Items         []Item `json:"items"`

	RID *string `json:"rid"` // of a create: a repeated request makes no second page
}

func problem(code, message string) *httpx.FieldError {
	return &httpx.FieldError{Code: code, Message: message}
}

// Validate checks everything that needs no database.
func (i Input) Validate() httpx.FieldErrors {
	errs := httpx.FieldErrors{}
	errs.Add("title", httpx.NameError(i.Title))
	errs.Add("time_zone", httpx.TimeZoneError(i.TimeZone))
	if i.Slug != "" && !validSlug.MatchString(i.Slug) {
		errs.Add("slug", problem("invalid", "expected 3 to 64 lower case letters, digits or dashes"))
	}
	if len([]rune(i.Intro)) > maxIntro {
		errs.Add("intro", problem("too_long", "expected at most 500 characters"))
	}
	if i.Lang != "en" && i.Lang != "ru" {
		errs.Add("lang", problem("invalid", "expected en or ru"))
	}
	errs.Add("items", itemsError(i.Items, i.Enabled))
	errs.Add("rid", httpx.RIDError(i.RID))
	return errs
}

func itemsError(items []Item, enabled bool) *httpx.FieldError {
	if enabled && len(items) == 0 {
		return problem("required", "a page that is on shows at least one object")
	}
	if len(items) > maxItems {
		return problem("too_long", "a page shows at most 100 objects")
	}
	seen := make(map[[2]string]bool, len(items))
	for _, item := range items {
		key := [2]string{item.Kind, item.ID}
		if seen[key] || !slices.Contains(kinds, item.Kind) || item.ID == "" || len(item.ID) > 64 {
			return problem("invalid", "expected sites, heartbeats, servers, backup jobs or error projects, each once")
		}
		seen[key] = true
		if len([]rune(strings.TrimSpace(item.PublicName))) > maxName {
			return problem("too_long", "a public name has at most 80 characters")
		}
		if !validMetrics(item) {
			return problem("invalid", "a server shows its CPU, memory or disk")
		}
	}
	return nil
}

// validMetrics: a server names at least one value, each once; no other kind names any.
func validMetrics(item Item) bool {
	if item.Kind != Server {
		return len(item.Metrics) == 0
	}
	unique := slices.Compact(slices.Sorted(slices.Values(item.Metrics)))
	return len(unique) > 0 && len(unique) == len(item.Metrics) &&
		!slices.ContainsFunc(unique, func(m string) bool { return !slices.Contains(Metrics, m) })
}

// randomSlug has 130 random bits, so nobody finds a page by guessing (S21-PG-1).
func randomSlug() string {
	var raw [17]byte
	_, _ = rand.Read(raw[:])
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw[:]))[:26]
}
