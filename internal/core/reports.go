package core

import (
	"encoding/json"
	"fmt"
	"time"
)

// ReportRow is a single provider observation. Only comparable slices may
// be added. A suppressed or unavailable reading has no numeric meaning.
type ReportRow struct {
	Day        string            `json:"day"`
	Metric     string            `json:"metric"`
	Unit       string            `json:"unit,omitempty"`
	Currency   string            `json:"currency,omitempty"`
	Status     string            `json:"status"`
	Note       string            `json:"note,omitempty"`
	Value      float64           `json:"value"`
	Dimensions map[string]string `json:"dimensions,omitempty"`
}

type ReportSnapshot struct {
	Report string      `json:"report"`
	Key    string      `json:"key"`
	Rows   []ReportRow `json:"rows"`
}

// ReportEvent carries a complete replacement partition through the normal
// product resolver and polling transaction. No report creates a sale or drop.
func ReportEvent(source, app, report, key string, at time.Time, rows []ReportRow) Event {
	payload, _ := json.Marshal(ReportSnapshot{report, key, rows})
	return Event{Source: source, App: app, Kind: "report_snapshot", Silent: true, OccurredAt: at, ObservedAt: at,
		DedupeKey: fmt.Sprintf("report:%q:%q:%q:%q", source, app, report, key), Payload: payload}
}
