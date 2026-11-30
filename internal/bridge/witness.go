package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/earakely-scale/OpenAgentSwarm/internal/state"
)

// FetchWitnessInfo asks a witness for its note key, to name it in a policy.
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
		return state.Witness{}, fmt.Errorf("witness info: %s", resp.Status)
	}
	var in struct{ VKey string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&in); err != nil {
		return state.Witness{}, err
	}
	return state.Witness{Name: strings.SplitN(in.VKey, "+", 2)[0], URL: url, VKey: in.VKey}, nil
}
