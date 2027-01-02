package appstore

import (
	"cmp"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/nickhirras/loot/internal/core"
)

const analyticsName = "apple_analytics"

// App Store Connect lists immutable instances by processing date. A later
// instance can replace several dates from the file, including old corrections.
// Retain the winning processing date even after the instance expires.
type analyticsState struct {
	Next int64                       `json:"next,omitempty"`
	Apps map[string]*analyticsCursor `json:"apps,omitempty"`
}

type analyticsCursor struct {
	App         string            `json:"app,omitempty"`
	Done        map[string]bool   `json:"done,omitempty"`
	Latest      map[string]string `json:"latest,omitempty"`
	HasReadings bool              `json:"has_readings,omitempty"`
}

type analyticsResource struct {
	ID         string
	Attributes struct {
		Name, AccessType, ProcessingDate, Granularity, URL string
		StoppedDueToInactivity                             bool
		SizeInBytes                                        int64
	}
}

// The ASC JWT belongs only on the API origin. Segment URLs are pre-signed
// downloads and are never logged, copied into the cursor or sent a JWT.
func (s *Source) analyticsList(ctx context.Context, path string) ([]analyticsResource, error) {
	base := s.baseURL() + "/v1/"
	next := base + path
	var all []analyticsResource
	for page := 0; next != ""; page++ {
		if page >= 100 || !strings.HasPrefix(next, base) {
			return nil, errBadAnalytics
		}
		var result struct {
			Data  []analyticsResource
			Links struct{ Next string }
		}
		if err := s.getASCJSON(ctx, s.tokens, next, &result); err != nil {
			return nil, err
		}
		all = append(all, result.Data...)
		next = result.Links.Next
	}
	return all, nil
}

func (s *Source) analyticsSegment(ctx context.Context, segment analyticsResource) ([]byte, error) {
	a := segment.Attributes
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil {
		return nil, errBadAnalytics
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, errBadAnalytics
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errBadAnalytics
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReportBytes+1))
	if err != nil || len(raw) > maxReportBytes || a.SizeInBytes > 0 && int64(len(raw)) != a.SizeInBytes {
		return nil, errBadAnalytics
	}
	body, err := gunzip(raw)
	if err != nil || len(body) >= maxReportBytes {
		return nil, errBadAnalytics
	}
	return body, nil
}

type analyticsJob struct {
	report   analyticsReport
	id, date string
}

func (s *Source) analyticsJobs(ctx context.Context, id string) ([]analyticsJob, bool, error) {
	requests, err := s.analyticsList(ctx, "apps/"+url.PathEscape(id)+"/analyticsReportRequests")
	if err != nil {
		return nil, false, err
	}
	var jobs []analyticsJob
	ongoing := false
	for _, req := range requests {
		switch req.Attributes.AccessType {
		case "ONGOING":
			ongoing = ongoing || !req.Attributes.StoppedDueToInactivity
		case "ONE_TIME_SNAPSHOT":
		default:
			continue
		}
		reports, err := s.analyticsList(ctx, "analyticsReportRequests/"+url.PathEscape(req.ID)+"/reports")
		if err != nil {
			return nil, false, err
		}
		for _, rep := range reports {
			typ, ok := analyticsType(rep.Attributes.Name)
			if !ok {
				continue
			}
			instances, err := s.analyticsList(ctx, "analyticsReports/"+url.PathEscape(rep.ID)+"/instances?filter%5Bgranularity%5D=DAILY")
			if err != nil {
				return nil, false, err
			}
			for _, inst := range instances {
				if inst.Attributes.Granularity != "DAILY" {
					continue
				}
				if _, err := time.Parse(core.DayLayout, inst.Attributes.ProcessingDate); err != nil {
					return nil, false, errBadAnalytics
				}
				jobs = append(jobs, analyticsJob{typ, inst.ID, inst.Attributes.ProcessingDate})
			}
		}
	}
	// Prioritize current coverage while older instances are backfilling.
	slices.SortFunc(jobs, func(a, b analyticsJob) int {
		return cmp.Or(cmp.Compare(b.date, a.date), cmp.Compare(a.id, b.id))
	})
	return jobs, ongoing, nil
}

func (s *Source) readAnalyticsJob(ctx context.Context, id string, job analyticsJob) (map[string][]core.ReportRow, error) {
	segments, err := s.analyticsList(ctx, "analyticsReportInstances/"+url.PathEscape(job.id)+"/segments")
	if err != nil {
		return nil, err
	}
	if len(segments) == 0 {
		return nil, errBadAnalytics
	}
	counts := analyticsCounts{}
	for _, seg := range segments {
		body, err := s.analyticsSegment(ctx, seg)
		if err != nil {
			return nil, err
		}
		if err := job.report.addSegment(body, id, counts); err != nil {
			return nil, err
		}
	}
	return counts.byDay(job.date), nil
}

func analyticsStatus(app, status, note string, now time.Time) core.Event {
	return core.ReportEvent(Name, app, analyticsName, "status", now, []core.ReportRow{{
		Day: core.DayOf(now), Metric: "status", Status: status, Note: note,
	}})
}

func analyticsError(app string, err error, now time.Time) core.Event {
	if errors.Is(err, errCredentials) {
		return analyticsStatus(app, "permission", "Check the Apple key's Sales and Reports, Finance or Admin access to this app.", now)
	}
	return analyticsStatus(app, "unavailable", "Analytics download incomplete. Loot will retry. Check report availability and segment format.", now)
}

func (s *Source) pollAnalyticsApp(ctx context.Context, id, app string, cursor *analyticsCursor, now time.Time) ([]core.Event, bool) {
	jobs, ongoing, err := s.analyticsJobs(ctx, id)
	if err != nil {
		return []core.Event{analyticsError(app, err, now)}, false
	}
	if cursor.Latest == nil {
		cursor.Latest = map[string]string{}
	}
	done := map[string]bool{}
	var events []core.Event
	var failed error
	backlog := false
	budget := 20
	for _, job := range jobs {
		if cursor.Done[job.id] || done[job.id] {
			done[job.id] = true
			continue
		}
		if budget <= 0 {
			backlog = true
			continue
		}
		budget--
		days, err := s.readAnalyticsJob(ctx, id, job)
		if err != nil {
			failed = err
			continue
		}
		for _, day := range slices.Sorted(maps.Keys(days)) {
			key := id + "/" + job.report.family + "/" + day
			if cursor.Latest[key] >= job.date {
				continue
			}
			// Keep a high-water mark for empty slices too. A historical
			// snapshot should never restore rows dropped by a correction.
			if len(days[day]) > 0 {
				cursor.HasReadings = true
			}
			if len(days[day]) > 0 || cursor.Latest[key] != "" {
				events = append(events, core.ReportEvent(Name, app, analyticsName, key, now, days[day]))
			}
			cursor.Latest[key] = job.date
		}
		done[job.id] = true
	}
	cursor.Done = done
	var status core.Event
	switch {
	case failed != nil:
		status = analyticsError(app, failed, now)
	case !ongoing:
		status = analyticsStatus(app, "unavailable", "Ask an Admin to create an ONGOING analytics request. A ONE_TIME_SNAPSHOT can restore historical coverage.", now)
	case len(jobs) == 0:
		status = analyticsStatus(app, "pending", "Awaiting daily Apple reports. Initial generation can take 1–2 days.", now)
	case backlog:
		status = analyticsStatus(app, "pending", "Backfilling daily instances. Historical coverage is incomplete.", now)
	case !cursor.HasReadings:
		status = analyticsStatus(app, "unavailable", "No matching observations yet. Apple may suppress low-volume data.", now)
	default:
		status = analyticsStatus(app, "measured", "Daily Apple reports can change for 2–5 days. Campaigns are thresholded and usage requires consent.", now)
	}
	return append(events, status), backlog
}

func (s *Source) pollAnalytics(ctx context.Context, st *analyticsState, now time.Time) []core.Event {
	if now.Unix() < st.Next {
		return nil
	}
	st.Next = now.Add(6 * time.Hour).Unix()
	if st.Apps == nil {
		st.Apps = map[string]*analyticsCursor{}
	}
	apps, err := s.analyticsList(ctx, "apps?limit=200&fields%5Bapps%5D=name")
	if err != nil {
		if len(s.Apps) == 0 {
			return []core.Event{analyticsError("", err, now)}
		}
		// A key can have report access but limited app metadata access.
		// Explicitly configured app IDs let us try the reporting API directly.
		for _, id := range s.Apps {
			apps = append(apps, analyticsResource{ID: id})
		}
	}
	allowed := allowSet(s.Apps)
	var events []core.Event
	for _, a := range apps {
		if allowed != nil && !allowed[a.ID] {
			continue
		}
		delete(allowed, a.ID)
		if st.Apps[a.ID] == nil {
			st.Apps[a.ID] = &analyticsCursor{}
		}
		// A temporary metadata failure or rename must not fork a partition.
		name := cmp.Or(st.Apps[a.ID].App, a.Attributes.Name, a.ID)
		st.Apps[a.ID].App = name
		e, backlog := s.pollAnalyticsApp(ctx, a.ID, name, st.Apps[a.ID], now)
		if backlog {
			st.Next = now.Add(pollInterval).Unix()
		}
		events = append(events, e...)
	}
	for id := range allowed {
		name := id
		if c := st.Apps[id]; c != nil && c.App != "" {
			name = c.App
		}
		events = append(events, analyticsStatus(name, "unavailable", "Apple did not list this app. Check its ID and the key's app access.", now))
	}
	return events
}
