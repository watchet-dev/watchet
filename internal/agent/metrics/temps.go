package metrics

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/watchet-dev/watchet/internal/clock"
)

const (
	hwmonDir     = "sys/class/hwmon"
	tempBudget   = 2 * time.Second
	maxTemps     = 64
	maxTempName  = 64
	cpuSensor    = "CPU"
	kindCPU      = "cpu"
	kindDisk     = "disk"
	kindOther    = "other"
	minMilliTemp = -40_000 // readings outside the range come from unconnected inputs
	maxMilliTemp = 125_000
)

var (
	tempInput      = regexp.MustCompile(`^temp\d+_input$`)
	nvmeController = regexp.MustCompile(`^nvme\d+$`)
	tempKindOrder  = map[string]int{kindCPU: 0, kindDisk: 1, kindOther: 2}

	errNoReading = errors.New("sensor gave no usable reading")
)

// Temp is one temperature sensor in °C. C is nil when the sensor is there but gave no usable reading.
type Temp struct {
	Name string   `json:"name"`
	Kind string   `json:"kind"`
	C    *float64 `json:"c"`
}

// tempChip is one hwmon device with its temperature inputs; several chips can feed one sensor.
type tempChip struct {
	dir, name, kind string
	inputs          []string
}

type chipReading struct {
	chip  tempChip
	milli int64
	err   error
}

// startTemps begins reading the sensors and returns a function that waits for them and completes the sample, so that
// slow chips and slow disks share the time of one tick (S3-COL-11).
func (c *Collector) startTemps(ctx context.Context, disks bool) func(*Sample) {
	chips, err := listTempChips(c.root, disks)
	if err != nil {
		c.warn("temperatures", err)
		return func(*Sample) {}
	}
	sensors := make(map[Temp]*float64, len(chips))
	results := make(chan chipReading, len(chips))
	waiting := 0
	for _, chip := range chips {
		sensors[Temp{Name: chip.name, Kind: chip.kind}] = nil
		if c.tryChip(chip, results) {
			waiting++
		}
	}
	tick, cancel := clock.WithTimeout(ctx, c.clock, tempBudget)
	record := func(result chipReading) {
		if result.err != nil {
			// An unconnected input is a normal state, sent as null.
			if !errors.Is(result.err, errNoReading) {
				c.warn("temperatures", fmt.Errorf("%s: %w", result.chip.name, result.err))
			}
			return
		}
		key, value := Temp{Name: result.chip.name, Kind: result.chip.kind}, float64(result.milli)/1000
		if sensors[key] == nil || *sensors[key] < value {
			sensors[key] = &value
		}
	}
	return func(sample *Sample) {
		defer cancel()
		for expired := false; waiting > 0 && !expired; {
			select {
			case result := <-results:
				record(result)
				waiting--
				continue
			default:
			}
			select {
			case result := <-results:
				record(result)
				waiting--
			case <-tick.Done():
				c.warn("temperatures", tick.Err())
				expired = len(results) == 0
			}
		}
		sample.Temps = sortedTemps(sensors)
	}
}

// tryChip reads a chip on its own goroutine, unless the previous read of it is still running.
func (c *Collector) tryChip(chip tempChip, results chan<- chipReading) bool {
	c.chipMu.Lock()
	defer c.chipMu.Unlock()
	if _, running := c.chipCalls[chip.dir]; running {
		return false
	}
	c.chipCalls[chip.dir] = struct{}{}
	go func() {
		milli, err := chip.read(c.root)
		c.chipMu.Lock()
		delete(c.chipCalls, chip.dir)
		c.chipMu.Unlock()
		results <- chipReading{chip, milli, err}
	}()
	return true
}

// sortedTemps lists each name once, for the first kind that has it: the hub refuses a sample with a repeated name.
func sortedTemps(sensors map[Temp]*float64) *[]Temp {
	temps := make([]Temp, 0, len(sensors))
	for sensor, value := range sensors {
		sensor.C = value
		temps = append(temps, sensor)
	}
	slices.SortFunc(temps, func(a, b Temp) int {
		return cmp.Or(cmp.Compare(tempKindOrder[a.Kind], tempKindOrder[b.Kind]), strings.Compare(a.Name, b.Name))
	})
	seen := make(map[string]bool, len(temps))
	temps = slices.DeleteFunc(temps, func(temp Temp) bool {
		taken := seen[temp.Name]
		seen[temp.Name] = true
		return taken
	})
	temps = temps[:min(len(temps), maxTemps)]
	return &temps
}

func listTempChips(root fs.FS, disks bool) ([]tempChip, error) {
	entries, err := fs.ReadDir(root, hwmonDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var chips []tempChip
	for _, entry := range entries {
		dir := path.Join(hwmonDir, entry.Name())
		raw, err := fs.ReadFile(root, dir+"/name")
		name := strings.TrimSpace(string(raw))
		kind := chipKind(name)
		if err != nil || kind == "" || kind == kindDisk && !disks {
			continue
		}
		files, err := fs.ReadDir(root, dir)
		if err != nil {
			continue
		}
		chip := tempChip{dir: dir, name: name, kind: kind}
		for _, file := range files {
			if tempInput.MatchString(file.Name()) && (kind != kindDisk || file.Name() == "temp1_input") {
				chip.inputs = append(chip.inputs, file.Name())
			}
		}
		if len(chip.inputs) == 0 {
			continue
		}
		switch kind {
		case kindCPU:
			chip.name = cpuSensor
		case kindDisk:
			chip.name = diskSensor(root, dir, name)
		}
		if chip.name = cleanName(chip.name); chip.name != "" {
			chips = append(chips, chip)
		}
	}
	return chips, nil
}

// chipKind maps the name of a hwmon chip to a sensor kind, "" for one that is not collected.
func chipKind(name string) string {
	switch name {
	case "", "amdgpu", "radeon", "nouveau", "i915", "xe":
		return ""
	case "coretemp", "k10temp", "k8temp", "zenpower", "via_cputemp", "soc_thermal":
		return kindCPU
	case "nvme", "drivetemp":
		return kindDisk
	}
	for prefix, kind := range map[string]string{"gpu": "", "cpu": kindCPU, "bigcore": kindCPU, "littlecore": kindCPU} {
		if strings.HasPrefix(name, prefix) {
			return kind
		}
	}
	return kindOther
}

// diskSensor names a disk after its NVMe controller or block device: hwmonN changes between boots.
func diskSensor(root fs.FS, dir, chip string) string {
	if link, err := fs.ReadLink(root, dir); err == nil {
		for part := range strings.SplitSeq(link, "/") {
			if nvmeController.MatchString(part) {
				return part
			}
		}
	}
	for _, children := range []string{"/device/nvme", "/device/block"} {
		if found, err := fs.ReadDir(root, dir+children); err == nil && len(found) > 0 {
			return found[0].Name()
		}
	}
	return chip
}

// cleanName makes a name the hub accepts (S3-ING-12), or "" when nothing is left of it.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	if len(name) <= maxTempName {
		return name
	}
	end := maxTempName
	for !utf8.RuneStart(name[end]) {
		end--
	}
	return name[:end]
}

// read returns the hottest usable input in thousandths of a degree.
func (chip tempChip) read(root fs.FS) (int64, error) {
	offset := chip.offsetInput(root)
	hottest, found, failure := int64(0), false, errNoReading
	for _, input := range chip.inputs {
		if input == offset {
			continue
		}
		raw, err := fs.ReadFile(root, chip.dir+"/"+input)
		if err != nil {
			failure = err
			continue
		}
		milli, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
		if err != nil || milli < minMilliTemp || milli > maxMilliTemp {
			continue
		}
		if !found || milli > hottest {
			hottest, found = milli, true
		}
	}
	if !found {
		return 0, failure
	}
	return hottest, nil
}

// offsetInput is the Tctl input of a chip that also has Tdie: Tctl carries a fixed offset on some Ryzen models.
func (chip tempChip) offsetInput(root fs.FS) string {
	if chip.kind != kindCPU {
		return ""
	}
	control, die := "", false
	for _, input := range chip.inputs {
		raw, err := fs.ReadFile(root, chip.dir+"/"+strings.TrimSuffix(input, "_input")+"_label")
		if err != nil {
			continue
		}
		switch strings.TrimSpace(string(raw)) {
		case "Tctl":
			control = input
		case "Tdie":
			die = true
		}
	}
	if !die {
		return ""
	}
	return control
}
