package hostmetrics

type latestObservation struct {
	tokenGen   int64
	version    uint64
	evaluation evaluation
	sample     metricRow
	receivedMS int64
	disks      []observedDisk
	diskTS     int64
	// disksPartial is set while the newest disk list misses a mount (S3-LAT-1).
	disksPartial bool
	docker       *dockerState
	containers   []observedContainer
	dockerTS     int64
	// history is the newest minute of the container history (S25-CH-2).
	history containerMinute
	temps   []observedTemp
	tempTS  int64
	fans    []observedFan
	fanTS   int64
	// clockSkew is set while every sample of the newest live message is outside the admission window (S3-ING-11).
	clockSkew *int64
}

func (l *latestObservation) apply(obs sample, receivedMS int64) {
	if obs.ts > l.sample.ts {
		l.sample = obs.metricRow
	}
	l.receivedMS = max(l.receivedMS, receivedMS)
	if obs.disks != nil && obs.ts > l.diskTS {
		l.disks, l.diskTS, l.disksPartial = obs.disks, obs.ts, obs.partial
	}
	if obs.temps != nil && obs.ts > l.tempTS {
		l.temps, l.tempTS = mergeTemps(l.temps, obs), obs.ts
	}
	if obs.fans != nil && obs.ts > l.fanTS {
		l.fans, l.fanTS = obs.fans, obs.ts
	}
	if obs.docker != nil && obs.ts > l.dockerTS {
		l.docker, l.containers, l.dockerTS = obs.docker, obs.containers, obs.ts
	}
}

// dropUnreported drops the groups the server stopped sending, once evaluate has seen the sample (S3-THR-9).
func (l *latestObservation) dropUnreported(after int64) {
	if l.evaluation.unreported("disk", after) {
		l.disks, l.diskTS, l.disksPartial = nil, 0, false
	}
	if l.evaluation.unreported("cpu_temp", after) {
		l.temps, l.tempTS = nil, 0
	}
	if l.evaluation.unreported("fans", after) {
		l.fans, l.fanTS = nil, 0
	}
}

func (l latestObservation) memPct() *float64 { return pctOf(l.sample.memUsed, l.sample.memTotal) }

func (l latestObservation) diskMaxPct() *float64 {
	if len(l.disks) == 0 {
		return nil
	}
	var best float64
	for _, d := range l.disks {
		best = max(best, d.pct())
	}
	return &best
}

func (d observedDisk) pct() float64 {
	if *d.Used+*d.Avail == 0 {
		return 0
	}
	// Rounding can exceed 100 for byte counts near the 2^50 limit, which the pct_max CHECK rejects.
	return min(100, 100*float64(*d.Used)/float64(*d.Used+*d.Avail))
}
