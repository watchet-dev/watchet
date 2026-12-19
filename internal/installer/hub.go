package installer

import (
	"bytes"
	_ "embed"
	"errors"
	"regexp"
	"text/template"
)

// HubImage is the repository of the hub image each release publishes (S8-REL-3).
const HubImage = "ghcr.io/watchet-dev/watchet-hub"

//go:embed install-hub.sh.tmpl
var hubTemplate string

var (
	hubScript       = template.Must(template.New("install-hub").Parse(hubTemplate))
	hubImagePattern = regexp.MustCompile("^[a-z0-9][a-z0-9._/:-]*$")
)

// RenderHub renders install-hub.sh of one release (S13-REL-1). repository links the docs of the release
// (release.Repository); image and version name the hub image the script installs.
func RenderHub(repository, image, version string) ([]byte, error) {
	if !validBase(repository) {
		return nil, errors.New("invalid release repository for hub installer")
	}
	if !hubImagePattern.MatchString(image) {
		return nil, errors.New("invalid image for hub installer")
	}
	if !installVersion.MatchString(version) {
		return nil, errors.New("invalid version for hub installer")
	}
	var out bytes.Buffer
	if err := hubScript.Execute(&out, struct{ Repository, Image, Version string }{repository, image, version}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
