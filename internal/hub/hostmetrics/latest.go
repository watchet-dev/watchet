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
	temps        []observedTemp
	tempTS       int64
	// clockSkew is set while every sample of the newest live message is outside the admission window (S3-ING-11).
	clockSkew *int64
}

// apply takes a new sample over; disks and temps the server has not sent for staleAfter seconds are dropped.
func (l *latestObservation) apply(obs sample, receivedMS, staleAfter int64) {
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
	if l.diskTS != 0 && obs.ts-l.diskTS > staleAfter {
		l.disks, l.diskTS, l.disksPartial = nil, 0, false
	}
	if l.tempTS != 0 && obs.ts-l.tempTS > staleAfter {
		l.temps, l.tempTS = nil, 0
	}
	if obs.docker != nil && obs.ts > l.dockerTS {
		l.docker, l.containers, l.dockerTS = obs.docker, obs.containers, obs.ts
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
