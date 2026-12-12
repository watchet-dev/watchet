package sites

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
)

// Latency histogram of an hour (S2-UP-5): bucket 0 holds 0 ms, bucket i ≥ 1 holds [1.1^(i−1), 1.1^i) ms.
const histBase = 1.1

var errHist = errors.New("sites: malformed latency histogram")

func bucketOf(ms int64) uint64 {
	if ms <= 0 {
		return 0
	}
	return 1 + uint64(math.Floor(math.Log(float64(ms))/math.Log(histBase)+1e-9))
}

func bucketValue(i int) int64 {
	if i == 0 {
		return 0
	}
	return int64(math.Round(math.Pow(histBase, float64(i)-0.5)))
}

// histOf encodes latencies as ascending uvarint (bucket, count) pairs; nil without latencies.
func histOf(latencies []int64) []byte {
	if len(latencies) == 0 {
		return nil
	}
	counts := map[uint64]uint64{}
	for _, ms := range latencies {
		counts[bucketOf(ms)]++
	}
	keys := make([]uint64, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]byte, 0, len(keys)*3)
	for _, k := range keys {
		out = binary.AppendUvarint(out, k)
		out = binary.AppendUvarint(out, counts[k])
	}
	return out
}

// histogram merges encoded hour histograms.
type histogram struct {
	counts []int64
	total  int64
}

func (h *histogram) merge(blob []byte) error {
	for len(blob) > 0 {
		bucket, n := binary.Uvarint(blob)
		if n <= 0 || bucket > 1000 {
			return errHist
		}
		count, m := binary.Uvarint(blob[n:])
		if m <= 0 || count > math.MaxInt32 {
			return errHist
		}
		blob = blob[n+m:]
		if int(bucket) >= len(h.counts) {
			h.counts = append(h.counts, make([]int64, int(bucket)+1-len(h.counts))...)
		}
		h.counts[bucket] += int64(count)
		h.total += int64(count)
	}
	return nil
}

// quantile returns the nearest-rank value for q in (0, 1], or nil for an empty histogram.
func (h *histogram) quantile(q float64) *int64 {
	if h.total == 0 {
		return nil
	}
	rank := max(1, int64(math.Ceil(q*float64(h.total))))
	var seen int64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			v := bucketValue(i)
			return &v
		}
	}
	return nil
}
