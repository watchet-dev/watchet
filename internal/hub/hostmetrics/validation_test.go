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

func TestS3_ING_1_S3_MSG_1_S3_MSG_2_S3_MSG_3_RejectBeforeQueueing(t *testing.T) {
	t.Parallel()
	tooManySamples := make([]string, 101)
	for i := range tooManySamples {
		tooManySamples[i] = fmt.Sprintf(`{"ts":%d}`, i+1)
	}
	tooManyDisks := make([]string, 65)
	for i := range tooManyDisks {
		tooManyDisks[i] = fmt.Sprintf(`{"mount":"/disk%d","used":0,"avail":0,"total":0}`, i)
	}
	tooManyContainers := make([]string, 51)
	for i := range tooManyContainers {
		tooManyContainers[i] = fmt.Sprintf(`{"name":"c%d","image":"img","state":"running"}`, i)
	}
	single := func(tail string) json.RawMessage { return sampleJSON(`{"ts":1,` + tail + `}`) }

	testCases := map[string]json.RawMessage{
		"too many bytes":                     single(`"unknown":"` + strings.Repeat("x", 256<<10) + `"`),
		"missing replay":                     json.RawMessage(`{"samples":[{"ts":1}]}`),
		"null replay":                        json.RawMessage(`{"replay":null,"samples":[{"ts":1}]}`),
		"wrong replay":                       json.RawMessage(`{"replay":"false","samples":[{"ts":1}]}`),
		"empty samples":                      json.RawMessage(`{"replay":true,"samples":[]}`),
		"too many samples":                   sampleJSON(strings.Join(tooManySamples, ",")),
		"missing ts":                         sampleJSON(`{}`),
		"zero ts":                            sampleJSON(`{"ts":0}`),
		"negative ts":                        sampleJSON(`{"ts":-1}`),
		"fractional ts":                      sampleJSON(`{"ts":1.5}`),
		"fractional bytes":                   single(`"mem":{"used":1.5,"total":4,"cached":0}`),
		"fractional disk":                    single(`"disks":[{"mount":"/","used":1.5,"avail":2,"total":4}]`),
		"fractional uptime":                  single(`"uptime_s":1.5`),
		"fractional container memory":        single(`"docker":{"state":"ok","error":""},"containers":[{"name":"web","state":"running","mem_used":1.5}]`),
		"descending ts":                      sampleJSON(`{"ts":2},{"ts":1}`),
		"duplicate ts":                       sampleJSON(`{"ts":2},{"ts":2}`),
		"null sample":                        sampleJSON(`null`),
		"wrong group":                        single(`"mem":[]`),
		"wrong field type":                   single(`"net":{"rx":"1","tx":0}`),
		"negative metric":                    single(`"cpu":-1`),
		"nonfinite metric":                   single(`"net":{"rx":1e999,"tx":0}`),
		"number too large":                   single(`"net":{"rx":9007199254740994,"tx":0}`),
		"cpu over 100":                       single(`"cpu":100.1`),
		"mem used exceeds total":             single(`"mem":{"used":2,"total":1,"cached":0}`),
		"swap used exceeds total":            single(`"swap":{"used":2,"total":1}`),
		"two load numbers":                   single(`"load":[1,2]`),
		"four load numbers":                  single(`"load":[1,2,3,4]`),
		"null load member":                   single(`"load":[null,2,3]`),
		"too many disks":                     single(`"disks":[` + strings.Join(tooManyDisks, ",") + `]`),
		"empty mount":                        single(`"disks":[{"mount":"","used":0,"avail":0,"total":0}]`),
		"long mount":                         single(`"disks":[{"mount":"/` + strings.Repeat("é", 64) + `","used":0,"avail":0,"total":0}]`),
		"relative mount":                     single(`"disks":[{"mount":"disk","used":0,"avail":0,"total":0}]`),
		"duplicate mount":                    single(`"disks":[{"mount":"/","used":0,"avail":0,"total":0},{"mount":"/","used":0,"avail":0,"total":0}]`),
		"negative disk":                      single(`"disks":[{"mount":"/","used":-1,"avail":0,"total":4}]`),
		"disk without total":                 single(`"disks":[{"mount":"/","used":1,"avail":0}]`),
		"too large and relative":             single(`"disks":[{"mount":"disk","used":0,"avail":0,"total":1125899906842625}]`),
		"too large and duplicate":            single(`"disks":[{"mount":"/","used":0,"avail":0,"total":1125899906842625},{"mount":"/","used":0,"avail":0,"total":0}]`),
		"disk sum over total":                single(`"disks":[{"mount":"/","used":100,"avail":2,"total":100}]`),
		"disk inodes over 100":               single(`"disks":[{"mount":"/","used":0,"avail":0,"total":0,"inodes_pct":101}]`),
		"partial without disks":              single(`"disks_partial":false`),
		"unknown docker state":               single(`"docker":{"state":"running","error":"","truncated":false}`),
		"unknown docker error":               single(`"docker":{"state":"unavailable","error":"denied","truncated":false}`),
		"too many containers":                single(`"docker":{"state":"ok","error":"","truncated":false},"containers":[` + strings.Join(tooManyContainers, ",") + `]`),
		"empty container name":               single(`"docker":{"state":"ok","error":""},"containers":[{"name":"","image":"","state":"running"}]`),
		"long container name":                single(`"docker":{"state":"ok","error":""},"containers":[{"name":"` + strings.Repeat("é", 65) + `","image":"","state":"running"}]`),
		"duplicate container name":           single(`"docker":{"state":"ok","error":""},"containers":[{"name":"x","image":"","state":"running"},{"name":"x","image":"","state":"exited"}]`),
		"long image":                         single(`"docker":{"state":"ok","error":""},"containers":[{"name":"x","image":"` + strings.Repeat("x", 257) + `","state":"running"}]`),
		"unsupported container state":        single(`"docker":{"state":"ok","error":""},"containers":[{"name":"x","image":"","state":"missing"}]`),
		"docker on replay":                   json.RawMessage(`{"replay":true,"samples":[{"ts":1,"docker":{"state":"ok","error":""}}]}`),
		"docker before newest":               sampleJSON(`{"ts":1,"docker":{"state":"ok","error":""}},{"ts":2}`),
		"containers without docker":          single(`"containers":[]`),
		"containers with unavailable docker": single(`"docker":{"state":"unavailable","error":"docker: timeout"},"containers":[]`),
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
