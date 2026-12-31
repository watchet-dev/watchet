package metrics

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxFans    = 64
	maxFanName = 64
	maxRPM     = 100_000
)

var fanInput = regexp.MustCompile(`^fan\d+_input$`)

// Fan is one fan in revolutions per minute: 0 when it stands still, RPM nil when it could not be read.
type Fan struct {
	Name string `json:"name"`
	RPM  *int64 `json:"rpm"`
}

// numberTwins gives the chips with fans that share a name a number, in the order of their devices: hwmonN changes
// between boots, and a fan must keep its name.
func numberTwins(root fs.FS, chips []hwmonChip) {
	twins := make(map[string][]int)
	for i, chip := range chips {
		if len(chip.fans) > 0 {
			twins[chip.fanName] = append(twins[chip.fanName], i)
		}
	}
	for _, indexes := range twins {
		slices.SortFunc(indexes, func(a, b int) int {
			return strings.Compare(devicePath(root, chips[a].dir), devicePath(root, chips[b].dir))
		})
		for n, i := range indexes[1:] {
			chips[i].fanName += " (" + strconv.Itoa(n+2) + ")"
		}
	}
}

// devicePath is where the link of a hwmon chip leads, without hwmonN.
func devicePath(root fs.FS, dir string) string {
	link, err := fs.ReadLink(root, dir)
	if err != nil {
		return dir
	}
	return path.Dir(link)
}

// readFans returns the fans of a chip by its name and their label, or their number when they have none.
func (chip hwmonChip) readFans(root fs.FS) []Fan {
	fans := make([]Fan, 0, len(chip.fans))
	seen := make(map[string]bool, len(chip.fans))
	for _, input := range chip.fans {
		number := strings.TrimSuffix(input, "_input")
		name := chip.fanName
		label, err := fs.ReadFile(root, chip.dir+"/"+number+"_label")
		if text := strings.TrimSpace(string(label)); err == nil && text != "" {
			name += " " + text
		} else if len(chip.fans) > 1 {
			name += " " + number
		}
		if name = cleanName(name, maxFanName); seen[name] {
			name = cleanName(chip.fanName, maxFanName-len(number)-1) + " " + number
		}
		seen[name] = true
		fan := Fan{Name: name}
		if raw, err := fs.ReadFile(root, chip.dir+"/"+input); err == nil {
			if rpm, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && rpm >= 0 && rpm <= maxRPM {
				fan.RPM = &rpm
			}
		}
		fans = append(fans, fan)
	}
	return fans
}

func sortedFans(fans []Fan) *[]Fan {
	slices.SortFunc(fans, func(a, b Fan) int { return strings.Compare(a.Name, b.Name) })
	fans = fans[:min(len(fans), maxFans)]
	return &fans
}
