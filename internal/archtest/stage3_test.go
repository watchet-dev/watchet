package archtest

import (
	"os"
	"strconv"
	"testing"
	"testing/fstest"
)

func TestS3_DB_4_S3_ST_1_MetricsTableOwnership(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/hub/app/raw.go":           {Data: []byte("package app; const sql = \"INSERT INTO metrics_raw VALUES (1)\"")},
		"internal/hub/app/hour.go":          {Data: []byte("package app; const sql = \"DELETE FROM disk_metrics_1h\"")},
		"internal/hub/app/status.go":        {Data: []byte("package app; const sql = \"UPDATE servers SET status = 'online'\"")},
		"internal/hub/app/transition.go":    {Data: []byte(`package app; const sql = "UPDATE servers SET status_since_ms = 1, grace_until_ms = 2"`)},
		"internal/hub/servers/config.go":    {Data: []byte("package servers; const sql = \"UPDATE servers SET docker_enabled = 0\"")},
		"internal/hub/servers/store.go":     {Data: []byte("package servers; var sql = \"UPDATE servers SET \" + assignments + \" WHERE workspace_id=? AND id=?\"")},
		"internal/hub/servers/status.go":    {Data: []byte("package servers; const sql = \"UPDATE servers SET last_sample_ms = NULL\"")},
		"internal/hub/servers/enroll.go":    {Data: []byte("package servers; const sql = \"UPDATE servers SET token_gen=1 WHERE EXISTS(SELECT 1 FROM workspaces WHERE status='active')\"")},
		"internal/hub/hostmetrics/store.go": {Data: []byte("package hostmetrics; const sql = \"UPDATE metrics_state SET minute_done = 0\"")},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S3-DB-4"]) != 6 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S3-DB-4"] {
		t.Error(finding)
	}
}

func TestS3_ARCH_1_S3_6_CollectorFileAccess(t *testing.T) {
	fixtures := fstest.MapFS{
		"internal/agent/metrics/bad.go":    {Data: []byte("package metrics; import \"os\"; var read = os.ReadFile; var open = os.Open")},
		"internal/agent/docker/unsafe.go":  {Data: []byte("package docker; import \"os\"; var stat = os.Stat; var entries = os.ReadDir")},
		"internal/agent/docker/command.go": {Data: []byte("package docker; import \"os/exec\"; var run = exec.Command")},
		"internal/agent/metrics/good.go":   {Data: []byte("package metrics; import \"io/fs\"; var read = fs.ReadFile")},
	}
	findings, err := inspectSources(fixtures)
	if err != nil || len(findings["S3-ARCH-1"]) != 5 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S3-ARCH-1"] {
		t.Error(finding)
	}
}

func TestS3_DOC_1_DockerDialStaysOnUnix(t *testing.T) {
	for _, test := range []struct {
		network string
		want    int
	}{
		{`"unix"`, 0},
		{`"tcp"`, 1},
		{`network`, 1},
	} {
		tree := fstest.MapFS{
			"internal/agent/docker/docker.go": {Data: []byte(`package docker
import "net"
func dial() { (&net.Dialer{}).DialContext(ctx, ` + test.network + `, address) }`)},
		}
		findings, err := inspectSources(tree)
		if err != nil || len(findings["S0-ARCH-7"]) != test.want {
			t.Fatalf("network %s: findings %v, error %v", test.network, findings, err)
		}
	}
}

func TestS3_WIRE_2_MetricsDependencies(t *testing.T) {
	const prefix = "github.com/watchet-dev/watchet/internal/"
	tree := fstest.MapFS{
		"internal/agent/docker/bad.go":         {Data: []byte("package docker; import " + strconv.Quote(prefix+"proto"))},
		"internal/agent/metrics/bad.go":        {Data: []byte("package metrics; import " + strconv.Quote(prefix+"hub/db"))},
		"internal/hub/hostmetrics/bad.go":      {Data: []byte("package hostmetrics; import (" + strconv.Quote(prefix+"hub/hostmetrics/api") + "; " + strconv.Quote(prefix+"hub/sites") + ")")},
		"internal/hub/hostmetrics/api/bad.go":  {Data: []byte("package api; import " + strconv.Quote(prefix+"hub/alerting"))},
		"internal/hub/hostmetrics/api/good.go": {Data: []byte("package api; import " + strconv.Quote(prefix+"hub/hostmetrics"))},
	}
	findings, err := inspectSources(tree)
	if err != nil || len(findings["S3-WIRE-2"]) != 5 {
		t.Fatalf("findings: %v, %v", findings, err)
	}
	findings, err = inspectSources(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findings["S3-WIRE-2"] {
		t.Error(finding)
	}
}
