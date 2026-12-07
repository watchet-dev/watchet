package docker

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// RunningContainers returns the names and images available for local backup setup.
func (c *Client) RunningContainers(ctx context.Context) ([]Container, error) {
	entries, err := c.list(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]Container, 0, len(entries))
	for _, e := range entries {
		if e.State == "running" && len(e.Names) != 0 {
			result = append(result, Container{Name: strings.TrimPrefix(e.Names[0], "/"), Image: e.Image, State: e.State})
		}
	}
	return result, nil
}

type ContainerConfig struct {
	Env    []string
	Labels map[string]string
}

func (c *Client) InspectConfig(ctx context.Context, name string) (ContainerConfig, error) {
	var response struct{ Config ContainerConfig }
	err := c.execJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(name)+"/json", nil, &response)
	return response.Config, err
}
