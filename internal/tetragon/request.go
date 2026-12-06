package tetragon

import (
	"encoding/json"
	"fmt"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/encoding/protojson"
)

// BuildRequest converts the configured allow and deny filters (protojson field names) into a GetEventsRequest.
func BuildRequest(allow, deny []map[string]any) (*tetragon.GetEventsRequest, error) {
	allowList, err := parseFilters("tetragon.allow", allow)
	if err != nil {
		return nil, err
	}
	denyList, err := parseFilters("tetragon.deny", deny)
	if err != nil {
		return nil, err
	}
	return &tetragon.GetEventsRequest{AllowList: allowList, DenyList: denyList}, nil
}

func parseFilters(key string, raw []map[string]any) ([]*tetragon.Filter, error) {
	filters := make([]*tetragon.Filter, 0, len(raw))
	for i, m := range raw {
		data, err := json.Marshal(m)
		if err != nil {
			return nil, fmt.Errorf("encode %s[%d]: %w", key, i, err)
		}
		f := &tetragon.Filter{}
		if err := protojson.Unmarshal(data, f); err != nil {
			return nil, fmt.Errorf("parse %s[%d] as a Tetragon Filter: %w", key, i, err)
		}
		filters = append(filters, f)
	}
	return filters, nil
}
