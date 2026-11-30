package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
	"github.com/earakely-scale/OpenAgentSwarm/internal/tlog"
)

// WitnessFromSpec names a witness for a policy from "<vkey>@<url>", which fits any c2sp.org/tlog-witness witness, or
// from a bare URL, whose verifier key an OAS witness gives at <url>/info.
func WitnessFromSpec(ctx context.Context, spec string) (state.Witness, error) {
	for _, scheme := range []string{"@https://", "@http://"} {
		if i := strings.Index(spec, scheme); i > 0 {
			return WitnessFromKey(spec[:i], spec[i+1:])
		}
	}
	return FetchWitnessInfo(ctx, spec)
}

// WitnessFromKey names a witness by its verifier key and URL.
func WitnessFromKey(vkey, url string) (state.Witness, error) {
	if _, err := tlog.NewVerifier(vkey); err != nil {
		return state.Witness{}, fmt.Errorf("witness key %q: %w", vkey, err)
	}
	return state.Witness{Name: strings.SplitN(vkey, "+", 2)[0], URL: strings.TrimSuffix(url, "/"), VKey: vkey}, nil
}

// FetchWitnessInfo asks an OAS witness for its verifier key, to name it in a policy.
func FetchWitnessInfo(ctx context.Context, url string) (state.Witness, error) {
	url = strings.TrimSuffix(url, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/info", nil)
	if err != nil {
		return state.Witness{}, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return state.Witness{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return state.Witness{}, fmt.Errorf("witness info: %s (name a witness without /info as <vkey>@<url>)",
			resp.Status)
	}
	var in struct{ VKey string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&in); err != nil {
		return state.Witness{}, err
	}
	return WitnessFromKey(in.VKey, url)
}
