package youtube

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nickhirras/loot/internal/core"
)

const reachReportTypeID = "channel_reach_basic_a1"

type reportingJob struct {
	ID           string `json:"id"`
	ReportTypeID string `json:"reportTypeId"`
	Name         string `json:"name"`
	CreateTime   string `json:"createTime"`
}

type reportingReport struct {
	ID          string `json:"id"`
	JobID       string `json:"jobId"`
	StartTime   string `json:"startTime"`
	EndTime     string `json:"endTime"`
	CreateTime  string `json:"createTime"`
	DownloadURL string `json:"downloadUrl"`
}

// CheckReporting verifies read-only access to the YouTube Reporting API
// without creating any jobs (used by `loot check`).
func (c *client) CheckReporting(ctx context.Context) error {
	if !c.hasOAuth() {
		return fmt.Errorf("youtube reporting requires OAuth credentials")
	}
	var listResp struct {
		Jobs []reportingJob `json:"jobs"`
	}
	return c.getJSON(ctx, c.reportingBaseURL+"/jobs", &listResp)
}

// EnsureReachJob finds an existing `channel_reach_basic_a1` job on the
// YouTube Reporting API or creates one if none exists. Requires the YouTube
// Reporting API to be enabled in Google Cloud Console and the existing
// `yt-analytics.readonly` OAuth scope.
func (c *client) EnsureReachJob(ctx context.Context) (string, error) {
	if !c.hasOAuth() {
		return "", fmt.Errorf("youtube reporting requires OAuth credentials")
	}

	var listResp struct {
		Jobs []reportingJob `json:"jobs"`
	}
	if err := c.getJSON(ctx, c.reportingBaseURL+"/jobs", &listResp); err != nil {
		return "", err
	}
	for _, j := range listResp.Jobs {
		if j.ReportTypeID == reachReportTypeID && j.ID != "" {
			return j.ID, nil
		}
	}

	var created reportingJob
	payload := map[string]string{
		"reportTypeId": reachReportTypeID,
		"name":         "Loot Reach Basic",
	}
	if err := c.postJSON(ctx, c.reportingBaseURL+"/jobs", payload, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", fmt.Errorf("youtube reporting: created reach job returned empty id")
	}
	return created.ID, nil
}

// ListReachReports returns available bulk CSV reports for a reporting job.
func (c *client) ListReachReports(ctx context.Context, jobID string) ([]reportingReport, error) {
	if !c.hasOAuth() {
		return nil, fmt.Errorf("youtube reporting requires OAuth credentials")
	}
	var out []reportingReport
	pageToken := ""
	for page := 0; page < 5; page++ {
		q := url.Values{}
		q.Set("pageSize", "100")
		if pageToken != "" {
			q.Set("pageToken", pageToken)
		}
		var resp struct {
			Reports       []reportingReport `json:"reports"`
			NextPageToken string            `json:"nextPageToken"`
		}
		endpoint := c.reportingBaseURL + "/jobs/" + url.PathEscape(jobID) + "/reports?" + q.Encode()
		if err := c.getJSON(ctx, endpoint, &resp); err != nil {
			return nil, err
		}
		out = append(out, resp.Reports...)
		if resp.NextPageToken == "" {
			break
		}
		pageToken = resp.NextPageToken
	}
	return out, nil
}

// DownloadReachCSV downloads a `channel_reach_basic_a1` report CSV and folds
// its rows into per-day SocialReach aggregates (channel totals + per-video
// impressions and weighted clicks).
func (c *client) DownloadReachCSV(ctx context.Context, downloadURL, account, channelID string) (map[string]core.SocialReach, error) {
	if !c.hasOAuth() {
		return nil, fmt.Errorf("youtube reporting requires OAuth credentials")
	}
	tok, err := c.tokenSource.Token()
	if err != nil {
		return nil, fmt.Errorf("youtube oauth token: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("read youtube reach csv: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &apiError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
	}

	var reader io.Reader = bytes.NewReader(raw)
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("gunzip youtube reach csv: %w", err)
		}
		defer gz.Close()
		reader = gz
	}

	return parseReachCSV(reader, account, channelID)
}

func parseReachCSV(r io.Reader, account, channelID string) (map[string]core.SocialReach, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, fmt.Errorf("read reach csv header: %w", err)
	}
	col := make(map[string]int, len(header))
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	dateIdx, hasDate := col["date"]
	imprIdx, hasImpr := col["video_thumbnail_impressions"]
	ctrIdx, hasCTR := col["video_thumbnail_impressions_ctr"]
	vidIdx, hasVid := col["video_id"]
	if !hasDate || !hasImpr || !hasCTR {
		return nil, fmt.Errorf("reach csv missing expected columns (got %v)", header)
	}

	byDay := make(map[string]core.SocialReach)
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read reach csv row: %w", err)
		}
		if dateIdx >= len(rec) || imprIdx >= len(rec) || ctrIdx >= len(rec) {
			continue
		}
		day := normalizeReportingDate(rec[dateIdx])
		if day == "" {
			continue
		}
		impr, err := strconv.Atoi(strings.TrimSpace(rec[imprIdx]))
		if err != nil || impr <= 0 {
			continue
		}
		ctr, err := strconv.ParseFloat(strings.TrimSpace(rec[ctrIdx]), 64)
		if err != nil || ctr < 0 {
			ctr = 0
		}
		// YouTube Reporting API exports CTR in 0..1 (e.g. 0.064); normalize
		// defensively if a percentage > 1 ever appears.
		if ctr > 1.0 {
			ctr = ctr / 100.0
		}
		clicks := float64(impr) * ctr

		agg := byDay[day]
		if agg.Account == "" {
			agg.Account = account
			agg.AccountID = channelID
			agg.ByVideo = make(map[string]core.SocialVideoReach)
		}
		agg.ThumbnailImpressions += impr
		agg.ThumbnailClicks += clicks

		if hasVid && vidIdx < len(rec) {
			vid := strings.TrimSpace(rec[vidIdx])
			if vid != "" {
				vr := agg.ByVideo[vid]
				vr.Impressions += impr
				vr.Clicks += clicks
				agg.ByVideo[vid] = vr
			}
		}
		byDay[day] = agg
	}

	for day, agg := range byDay {
		agg.ThumbnailClicks = round2(agg.ThumbnailClicks)
		for vid, vr := range agg.ByVideo {
			vr.Clicks = round2(vr.Clicks)
			agg.ByVideo[vid] = vr
		}
		byDay[day] = agg
	}
	return byDay, nil
}

func normalizeReportingDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 8 && !strings.Contains(s, "-") {
		return s[:4] + "-" + s[4:6] + "-" + s[6:8]
	}
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		return s
	}
	return ""
}

func (c *client) postJSON(ctx context.Context, rawURL string, body any, out any) error {
	if c.tokenSource == nil {
		return fmt.Errorf("youtube post requires OAuth credentials")
	}
	tok, err := c.tokenSource.Token()
	if err != nil {
		return fmt.Errorf("youtube oauth token: %w", err)
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read youtube response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ae := &apiError{StatusCode: resp.StatusCode}
		var errBody struct {
			Error struct {
				Message string `json:"message"`
				Errors  []struct {
					Reason string `json:"reason"`
				} `json:"errors"`
			} `json:"error"`
		}
		if json.Unmarshal(respBody, &errBody) == nil && errBody.Error.Message != "" {
			ae.Message = errBody.Error.Message
			if len(errBody.Error.Errors) > 0 {
				ae.Reason = errBody.Error.Errors[0].Reason
			}
		} else {
			ae.Message = strings.TrimSpace(string(respBody))
		}
		return ae
	}
	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("decode youtube response: %w", err)
		}
	}
	return nil
}
