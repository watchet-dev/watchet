package hostmetrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/gateway"
	"github.com/watchet-dev/watchet/internal/proto"
)

type metricsSessionFake struct {
	peer   gateway.Peer
	verify func(context.Context, *db.Tx) error
}

func (s metricsSessionFake) Peer() gateway.Peer { return s.peer }
func (s metricsSessionFake) Verify(ctx context.Context, tx *db.Tx) error {
	if s.verify != nil {
		return s.verify(ctx, tx)
	}
	return nil
}

func (s metricsSessionFake) Write(context.Context, func(*db.Tx) error) error {
	panic("async handler must use the batch transaction")
}

func sampleJSON(sample string) json.RawMessage {
	return json.RawMessage(`{"replay":false,"samples":[` + sample + `]}`)
}

func TestS3_ING_1_S3_MSG_1_RejectBeforeQueueing(t *testing.T) {
	t.Parallel()
	tooManySamples := make([]string, 101)
	for i := range tooManySamples {
		tooManySamples[i] = fmt.Sprintf(`{"ts":%d}`, i+1)
	}
	testCases := map[string]json.RawMessage{
		"too many bytes":   sampleJSON(`{"ts":1,"unknown":"` + strings.Repeat("x", 256<<10) + `"}`),
		"not JSON":         sampleJSON(`{"ts":1,"cpu":}`),
		"missing replay":   json.RawMessage(`{"samples":[{"ts":1}]}`),
		"null replay":      json.RawMessage(`{"replay":null,"samples":[{"ts":1}]}`),
		"wrong replay":     json.RawMessage(`{"replay":"false","samples":[{"ts":1}]}`),
		"empty samples":    json.RawMessage(`{"replay":true,"samples":[]}`),
		"too many samples": sampleJSON(strings.Join(tooManySamples, ",")),
		"missing ts":       sampleJSON(`{}`),
		"zero ts":          sampleJSON(`{"ts":0}`),
		"negative ts":      sampleJSON(`{"ts":-1}`),
		"fractional ts":    sampleJSON(`{"ts":1.5}`),
		"descending ts":    sampleJSON(`{"ts":2},{"ts":1}`),
		"duplicate ts":     sampleJSON(`{"ts":2},{"ts":2}`),
		"null sample":      sampleJSON(`null`),
		"wrong sample":     sampleJSON(`{"ts":1},5`),
	}
	// No batchers are installed. Queuing any of these payloads fails the test.
	s := &Service{clock: clock.Real()}
	for name, data := range testCases {
		t.Run(name, func(t *testing.T) {
			err := s.handleMetrics(t.Context(), metricsSessionFake{}, proto.Envelope{Type: "metrics", Data: data}, func(err error) {
				t.Errorf("completion called with %v", err)
			})
			if !errors.Is(err, gateway.ErrBadMessage) {
				t.Fatalf("validation error = %v", err)
			}
		})
	}
}

// Agent and hub are updated independently: a value this hub does not know costs only itself.
func TestS3_ING_1_S3_MSG_2_S3_MSG_3_OddPartIsLeftOut(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, part, odd string }{
		{"fractional bytes", `"mem":{"used":1.5,"total":4,"cached":0}`, "mem"},
		{"mem used exceeds total", `"mem":{"used":2,"total":1,"cached":0}`, "mem"},
		{"wrong group", `"mem":[]`, "mem"},
		{"swap used exceeds total", `"swap":{"used":2,"total":1}`, "swap"},
		{"wrong field type", `"net":{"rx":"1","tx":0}`, "net"},
		{"nonfinite metric", `"net":{"rx":1e999,"tx":0}`, "net"},
		{"number too large", `"net":{"rx":9007199254740994,"tx":0}`, "net"},
		{"negative metric", `"diskio":{"read":-1,"write":0}`, "diskio"},
		{"two load numbers", `"load":[1,2]`, "load"},
		{"four load numbers", `"load":[1,2,3,4]`, "load"},
		{"null load member", `"load":[null,2,3]`, "load"},
		{"disks not a list", `"disks":{}`, "disks"},
		{"wrong partial", `"disks":[],"disks_partial":"no"`, "disks_partial"},
		{"unknown docker state", `"docker":{"state":"running","error":"","truncated":false}`, "docker"},
		{"containers without docker", `"containers":[]`, "containers"},
		{"containers with unavailable docker", `"docker":{"state":"unavailable","error":"docker: timeout"},"containers":[]`, "containers"},
	} {
		message, err := decodeMetrics(sampleJSON(`{"ts":1,"cpu":7,"uptime_s":5,` + tt.part + `}`))
		if err != nil || !message.odd[tt.odd] || len(message.odd) != 1 {
			t.Errorf("%s: odd = %v, %v", tt.name, message.odd, err)
			continue
		}
		got := message.samples[0]
		if *got.cpu != 7 || *got.uptime != 5 || got.memUsed != nil || got.memTotal != nil || got.swapTotal != nil || got.netRX != nil ||
			got.netTX != nil || got.diskWrite != nil || got.load1 != nil || len(got.disks) != 0 || got.partial || len(got.containers) != 0 {
			t.Errorf("%s: sample = %+v", tt.name, got)
		}
	}
	for part, odd := range map[string]string{`"cpu":100.1`: "cpu", `"cpu":-1`: "cpu", `"uptime_s":1.5`: "uptime_s"} {
		message, err := decodeMetrics(sampleJSON(`{"ts":1,"load":[1,2,3],` + part + `}`))
		if err != nil || !message.odd[odd] || message.samples[0].cpu != nil || message.samples[0].uptime != nil || *message.samples[0].load5 != 2 {
			t.Errorf("%s: %+v, %v", part, message, err)
		}
	}
	for name, raw := range map[string]json.RawMessage{
		"replay":        json.RawMessage(`{"replay":true,"samples":[{"ts":1,"cpu":7,"docker":{"state":"ok","error":""},"containers":[]}]}`),
		"before newest": sampleJSON(`{"ts":1,"cpu":7,"docker":{"state":"ok","error":""}},{"ts":2}`),
	} {
		if message, err := decodeMetrics(raw); err != nil || message.samples[0].docker != nil || *message.samples[0].cpu != 7 {
			t.Errorf("docker on %s: %+v, %v", name, message, err)
		}
	}
	message, err := decodeMetrics(sampleJSON(`{"ts":1,"cpu":null,"mem":null,"disks":null,"temps":null,"future":[1]}`))
	if err != nil || len(message.odd) != 0 || message.samples[0].disks != nil || message.samples[0].temps != nil {
		t.Errorf("a sample of failed collectors = %+v, %v", message, err)
	}
}

func TestS3_ING_1_OddDisksAndContainersAreLeftOut(t *testing.T) {
	t.Parallel()
	const good = `{"mount":"/","used":95,"avail":5,"total":100,"inodes_pct":3}`
	for name, disk := range map[string]string{
		"fractional":              `{"mount":"/a","used":1.5,"avail":2,"total":4}`,
		"negative":                `{"mount":"/a","used":-1,"avail":0,"total":4}`,
		"without total":           `{"mount":"/a","used":1,"avail":0}`,
		"without a mount":         `{"mount":"","used":0,"avail":0,"total":0}`,
		"long mount":              `{"mount":"/` + strings.Repeat("é", 64) + `","used":0,"avail":0,"total":0}`,
		"relative mount":          `{"mount":"disk","used":0,"avail":0,"total":0}`,
		"duplicate":               `{"mount":"/","used":0,"avail":0,"total":0}`,
		"too large and relative":  `{"mount":"disk","used":0,"avail":0,"total":1125899906842625}`,
		"too large and duplicate": `{"mount":"/","used":0,"avail":0,"total":1125899906842625}`,
		"sum over total":          `{"mount":"/a","used":100,"avail":2,"total":100}`,
		"null":                    `null`,
	} {
		got := decodeSample(t, `{"ts":1,"cpu":7,"disks":[`+good+`,`+disk+`],"disks_partial":false}`)
		if *got.cpu != 7 || len(got.disks) != 1 || got.disks[0].Mount != "/" || *got.disks[0].Used != 95 || !got.partial {
			t.Errorf("%s disk: %+v", name, got)
		}
	}
	got := decodeSample(t, `{"ts":1,"disks":[{"mount":"/","used":0,"avail":0,"total":0,"inodes_pct":101}]}`)
	if len(got.disks) != 1 || got.disks[0].InodesPct != nil || got.partial {
		t.Errorf("odd inode share: %+v", got)
	}
	many := func(n int, format string) string {
		entries := make([]string, n)
		for i := range entries {
			entries[i] = fmt.Sprintf(format, i)
		}
		return strings.Join(entries, ",")
	}
	got = decodeSample(t, `{"ts":1,"disks":[`+many(65, `{"mount":"/disk%d","used":0,"avail":0,"total":0}`)+`]}`)
	if len(got.disks) != 64 || !got.partial {
		t.Errorf("65 disks: %d, partial %v", len(got.disks), got.partial)
	}

	containers := func(list string) sample {
		t.Helper()
		return decodeSample(t, `{"ts":1,"cpu":7,"docker":{"state":"ok","error":"","truncated":false},"containers":[`+list+`]}`)
	}
	const web = `{"name":"web","image":"nginx","state":"running","cpu":2,"mem_used":3,"mem_limit":4}`
	for name, container := range map[string]string{
		"empty name":        `{"name":"","image":"","state":"running"}`,
		"long name":         `{"name":"` + strings.Repeat("é", 65) + `","image":"","state":"running"}`,
		"duplicate":         `{"name":"web","image":"","state":"exited"}`,
		"unknown state":     `{"name":"x","image":"","state":"sleeping"}`,
		"fractional memory": `{"name":"x","state":"running","mem_used":1.5}`,
	} {
		got := containers(web + "," + container)
		if *got.cpu != 7 || len(got.containers) != 1 || got.containers[0].Image != "nginx" || !got.docker.incomplete {
			t.Errorf("%s container: %+v", name, got)
		}
	}
	if got = containers(many(51, `{"name":"c%d","image":"img","state":"running"}`)); len(got.containers) != 50 || !got.docker.incomplete {
		t.Errorf("51 containers: %+v", got)
	}
	got = containers(web + `,{"name":"x","image":"` + strings.Repeat("x", 257) + `","state":"exited","cpu":101,"mem_used":-1,"mem_limit":5}`)
	if c := got.containers; len(c) != 2 || got.docker.incomplete || c[1].Image != "" || c[1].State != "exited" || c[1].CPU != nil || c[1].MemUsed != nil {
		t.Errorf("container with odd values: %+v", got)
	}
	got = decodeSample(t, `{"ts":1,"docker":{"state":"unavailable","error":"docker: api too old","truncated":false}}`)
	if got.docker == nil || got.docker.State != "unavailable" || got.docker.Error != dockerFailed {
		t.Errorf("unknown docker error: %+v", got.docker)
	}
	got = decodeSample(t, `{"ts":1,"docker":{"state":"ok","error":""}}`)
	if got.docker == nil || !got.docker.incomplete {
		t.Errorf("docker without a container list: %+v", got.docker)
	}
}

// A network file system may report any size: AWS EFS answers 8 EiB, and some FUSE mounts report the whole 64 bits.
func TestS3_ING_1_TooLargeMountIsLeftOut(t *testing.T) {
	t.Parallel()
	for name, large := range map[string]string{
		"just over":  `"used":0,"avail":0,"total":1125899906842625`,
		"efs":        `"used":217055232,"avail":9223372036636672000,"total":9223372036853727232`,
		"whole uint": `"used":0,"avail":18446744073709551615,"total":18446744073709551615`,
	} {
		t.Run(name, func(t *testing.T) {
			message, err := decodeMetrics(sampleJSON(`{"ts":1,"cpu":5},{"ts":2,"cpu":7,"disks_partial":false,"disks":[` +
				`{"mount":"/","used":95,"avail":5,"total":100},{"mount":"/mnt/share",` + large + `},` +
				`{"mount":"/srv","used":0,"avail":1125899906842624,"total":1125899906842624}]}`))
			if err != nil || len(message.samples) != 2 {
				t.Fatalf("message = %+v, %v", message, err)
			}
			got := message.samples[1]
			if *got.cpu != 7 || got.partial || len(got.disks) != 2 || got.disks[0].Mount != "/" || *got.disks[0].Used != 95 ||
				got.disks[1].Mount != "/srv" || *got.disks[1].Total != maxDiskBytes {
				t.Fatalf("sample = %+v", got)
			}
		})
	}
	message, err := decodeMetrics(sampleJSON(`{"ts":1,"disks_partial":false,"disks":[{"mount":"/mnt/share","used":0,"avail":0,"total":1125899906842625}]}`))
	if err != nil || message.samples[0].disks == nil || len(message.samples[0].disks) != 0 {
		t.Fatalf("a sample with only a large mount = %+v, %v", message, err)
	}
}
