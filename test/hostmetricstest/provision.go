//go:build memtest

package hostmetricstest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/gateway/gatewaytest"
)

func New(t *testing.T, client *http.Client, c clock.Clock, origin, name, id, token string) *FakeAgent {
	t.Helper()
	return Wrap(t, gatewaytest.New(t, client, origin, token), c, name, id)
}

// Enroll exchanges an enrollment code through the fixture hub's real endpoint.
func Enroll(ctx context.Context, client *http.Client, origin, name, code, fixtureIP string) (id, token string, err error) {
	body, err := json.Marshal(map[string]string{"hostname": name, "code": code})
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/watchet/agent/enroll", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", fixtureIP)
	res, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("enrollment returned HTTP %d", res.StatusCode)
	}
	var response struct {
		ID    string `json:"server_id"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
		return "", "", err
	}
	return response.ID, response.Token, nil
}
