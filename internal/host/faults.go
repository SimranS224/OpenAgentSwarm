//go:build faults

package host

import (
	"os"
	"strings"
)

// A test-bed build (go build -tags faults) can censor members: the file OAS_FAULT_CENSOR_FILE names lists the agents
// whose messages the host refuses, comma-separated, read at every message so a test can turn it on and off. Release
// builds leave this file out, so they have no fault modes.
func init() {
	faultRefuse = func(author string) bool {
		raw, err := os.ReadFile(os.Getenv("OAS_FAULT_CENSOR_FILE"))
		if err != nil {
			return false
		}
		for _, a := range strings.Split(strings.TrimSpace(string(raw)), ",") {
			if a == author {
				return true
			}
		}
		return false
	}
}
