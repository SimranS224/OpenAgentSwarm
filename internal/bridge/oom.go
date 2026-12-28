package bridge

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// memoryEvents is the file in which Linux counts what it did to this bridge's processes, a check's among them, when
// memory ran out; "" where there is none, as on another system or under the first version of control groups.
var memoryEvents = func() string {
	raw, _ := os.ReadFile("/proc/self/cgroup")
	for _, line := range strings.Split(string(raw), "\n") {
		if group, ok := strings.CutPrefix(line, "0::"); ok {
			return filepath.Join("/sys/fs/cgroup", group, "memory.events")
		}
	}
	return ""
}

// oomKills is how many of this bridge's processes the system has killed because memory ran out, 0 where it doesn't
// say. They needn't be a check's: the bridge's group also holds whatever else it started.
func oomKills() int {
	raw, _ := os.ReadFile(memoryEvents())
	for _, line := range strings.Split(string(raw), "\n") {
		if n, ok := strings.CutPrefix(line, "oom_kill "); ok {
			kills, _ := strconv.Atoi(n)
			return kills
		}
	}
	return 0
}
