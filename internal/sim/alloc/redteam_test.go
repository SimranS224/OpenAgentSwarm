package alloc

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The red team's table (docs/rules-5/red-team-review.md): a ring that contests every honest claim it can and releases
// each it wins at once.

func griefTable(b *strings.Builder, seeds int) {
	header(b, "Table R4. A ring that contests honest claims and releases what it wins (60 tasks in six layers)",
		append([]string{"tasks", "rules", "ring", "griefed / 100"}, resultCols...)...)
	for _, base := range []struct {
		name string
		cfg  Config
	}{{"planned", planned()}, {"arriving", arriving()}} {
		for _, v := range []struct {
			name, ring string
			set        func(*Config)
		}{
			{"rules 4: first come, needs unread", "takes value", func(c *Config) { *c = Rules4(*c) }},
			{"rules 5", "takes value", func(c *Config) { *c = Rules5(*c) }},
			{"rules 5", "griefs", func(c *Config) { *c = Rules5(*c); c.Grief = true }},
		} {
			cfg := base.cfg
			v.set(&cfg)
			r := Pool(cfg, seeds)
			row(b, append([]string{base.name, v.name, v.ring, fmt.Sprintf("%.1f",
				100*Rate(float64(r.Griefed), float64(r.Accepted)))}, cells(r)...)...)
		}
	}
}

// TestRedTeamTables prints the red team's table; OAS_SIM_TABLES=n pools n runs for each row.
func TestRedTeamTables(t *testing.T) {
	seeds, _ := strconv.Atoi(os.Getenv("OAS_SIM_TABLES"))
	if seeds <= 0 {
		t.Skip("set OAS_SIM_TABLES to the runs per row to print the red team's table")
	}
	var b strings.Builder
	griefTable(&b, seeds)
	t.Log(b.String())
}
