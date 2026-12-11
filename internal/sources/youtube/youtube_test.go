package youtube

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/nickhirras/loot/internal/core"
)

func TestParseISO8601Duration(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"PT45S", 45},
		{"PT12M34S", 754},
		{"PT1H2M3S", 3723},
		{"PT2M", 120},
		{"P1DT1H", 90000},
		{"", 0},
		{"invalid", 0},
	}
	for _, tt := range tests {
		if got := parseISO8601Duration(tt.in); got != tt.want {
			t.Errorf("parseISO8601Duration(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestOAuthPollBackfillMilestonesBreakoutsAndRevenue(t *testing.T) {
	subs := "980"
	videoViews := "8500"
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-access-token" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/youtube/v3/channels":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{
						"id": "UC1234567890123456789012",
						"snippet": map[string]any{
							"title":     "Mira Builds",
							"customUrl": "@mira_builds",
						},
						"statistics": map[string]any{
							"viewCount":       "245000",
							"subscriberCount": subs,
							"videoCount":      "38",
						},
						"contentDetails": map[string]any{
							"relatedPlaylists": map[string]any{
								"uploads": "UU1234567890123456789012",
							},
						},
					},
				},
			})

		case "/youtube/v3/playlistItems":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{
						"contentDetails": map[string]any{
							"videoId":          "vidBreakout",
							"videoPublishedAt": "2026-12-09T16:00:00Z",
						},
					},
				},
			})

		case "/youtube/v3/videos":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{
						"id": "vidBreakout",
						"snippet": map[string]any{
							"title":       "Building Loot in Go + Svelte",
							"publishedAt": "2026-12-09T16:00:00Z",
						},
						"statistics": map[string]any{
							"viewCount":    videoViews,
							"likeCount":    "420",
							"commentCount": "51",
						},
						"contentDetails": map[string]any{
							"duration": "PT14M20S",
						},
					},
				},
			})

		case "/v2/reports":
			metrics := r.URL.Query().Get("metrics")
			dims := r.URL.Query().Get("dimensions")
			switch {
			case dims == "day" && strings.Contains(metrics, "estimatedRevenue"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "day"},
						map[string]any{"name": "estimatedRevenue"},
						map[string]any{"name": "estimatedAdRevenue"},
						map[string]any{"name": "estimatedRedPartnerRevenue"},
						map[string]any{"name": "grossRevenue"},
						map[string]any{"name": "cpm"},
						map[string]any{"name": "playbackBasedCpm"},
						map[string]any{"name": "monetizedPlaybacks"},
						map[string]any{"name": "adImpressions"},
					},
					"rows": []any{
						[]any{"2026-12-08", 14.50, 12.10, 2.40, 26.30, 8.20, 10.40, 1400, 1900},
					},
				})

			case dims == "day":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "day"},
						map[string]any{"name": "views"},
						map[string]any{"name": "estimatedMinutesWatched"},
						map[string]any{"name": "averageViewDuration"},
						map[string]any{"name": "averageViewPercentage"},
						map[string]any{"name": "subscribersGained"},
						map[string]any{"name": "subscribersLost"},
						map[string]any{"name": "likes"},
						map[string]any{"name": "comments"},
						map[string]any{"name": "shares"},
					},
					"rows": []any{
						[]any{"2026-12-08", 3500, 4200, 310, 45.2, 18, 2, 150, 14, 9},
						[]any{"2026-12-09", 4100, 5100, 335, 48.6, 25, 3, 210, 22, 12},
						[]any{"2026-12-10", 2900, 3600, 320, 47.0, 14, 1, 130, 11, 7},
					},
				})

			case dims == "day,insightTrafficSourceType":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "day"},
						map[string]any{"name": "insightTrafficSourceType"},
						map[string]any{"name": "views"},
						map[string]any{"name": "estimatedMinutesWatched"},
					},
					"rows": []any{
						[]any{"2026-12-10", "SUBSCRIBER", 1200, 1600},
						[]any{"2026-12-10", "RELATED_VIDEO", 900, 1100},
						[]any{"2026-12-10", "YT_SEARCH", 800, 900},
					},
				})

			case dims == "day,subscribedStatus":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "day"},
						map[string]any{"name": "subscribedStatus"},
						map[string]any{"name": "views"},
						map[string]any{"name": "estimatedMinutesWatched"},
					},
					"rows": []any{
						[]any{"2026-12-10", "SUBSCRIBER", 950, 1400},
						[]any{"2026-12-10", "NON_SUBSCRIBER", 1950, 2200},
					},
				})

			case dims == "video":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "video"},
						map[string]any{"name": "views"},
						map[string]any{"name": "estimatedMinutesWatched"},
						map[string]any{"name": "averageViewDuration"},
						map[string]any{"name": "averageViewPercentage"},
						map[string]any{"name": "subscribersGained"},
						map[string]any{"name": "subscribersLost"},
						map[string]any{"name": "shares"},
					},
					"rows": []any{
						[]any{"vidBreakout", 8500, 28800, 405, 47.1, 115, 4, 62},
					},
				})

			case dims == "creatorContentType" && strings.Contains(metrics, "estimatedMinutesWatched"):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "creatorContentType"},
						map[string]any{"name": "estimatedMinutesWatched"},
						map[string]any{"name": "views"},
					},
					"rows": []any{
						[]any{"VIDEO_ON_DEMAND", 216000, 180000}, // 3,600h
						[]any{"SHORTS", 60000, 220000},           // excluded from 4k watch hours
					},
				})

			case dims == "creatorContentType" && metrics == "views":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"columnHeaders": []any{
						map[string]any{"name": "creatorContentType"},
						map[string]any{"name": "views"},
					},
					"rows": []any{
						[]any{"SHORTS", 185000},
					},
				})

			default:
				http.Error(w, "unexpected analytics query: "+r.URL.RawQuery, http.StatusBadRequest)
			}

		case "/v1/jobs":
			if r.Method == http.MethodPost {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id":           "job-reach-1",
					"reportTypeId": reachReportTypeID,
					"name":         "Loot Reach Basic",
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jobs": []any{
					map[string]any{"id": "job-reach-1", "reportTypeId": reachReportTypeID},
				},
			})

		case "/v1/jobs/job-reach-1/reports":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"reports": []any{
					map[string]any{
						"id":          "rep-20261209",
						"jobId":       "job-reach-1",
						"downloadUrl": "http://" + r.Host + "/download/rep-20261209.csv.gz",
					},
				},
			})

		case "/download/rep-20261209.csv.gz":
			csvBody := "date,channel_id,video_id,video_thumbnail_impressions,video_thumbnail_impressions_ctr\n" +
				"20261209,UC1234567890123456789012,vidBreakout,50000,0.072\n" +
				"20261209,UC1234567890123456789012,vidOlder,10000,0.050\n"
			var gzBuf bytes.Buffer
			gz := gzip.NewWriter(&gzBuf)
			_, _ = gz.Write([]byte(csvBody))
			_ = gz.Close()
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(gzBuf.Bytes())

		default:
			http.Error(w, "not found: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer srv.Close()

	src, err := New(Options{
		Channels: []ChannelConfig{
			{
				ID:          "mine",
				TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-access-token"}),
			},
		},
		DataBaseURL:      srv.URL + "/youtube/v3",
		AnalyticsBaseURL: srv.URL + "/v2",
		ReportingBaseURL: srv.URL + "/v1",
		Client:           srv.Client(),
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new youtube source: %v", err)
	}

	// Check should pass with nil error when Data + Analytics + Monetary all succeed.
	if err := src.Check(context.Background()); err != nil {
		t.Fatalf("check failed: %v", err)
	}

	// First poll: backfill snapshots + settled revenue, NO historical milestone/breakout drops.
	evs1, state1, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("first poll: %v", err)
	}

	var profiles, posts, revRows, reachRows, drops int
	var todayProfile core.SocialProfile
	var vidPost core.SocialPost
	var reachPayload core.SocialReach
	var revEv core.Event
	for _, ev := range evs1 {
		switch ev.Kind {
		case core.KindSocialProfile:
			profiles++
			if ev.Day == "2026-12-10" {
				_ = json.Unmarshal(ev.Payload, &todayProfile)
			}
		case core.KindSocialPost:
			posts++
			_ = json.Unmarshal(ev.Payload, &vidPost)
		case core.KindAdRevenue:
			revRows++
			revEv = ev
		case core.KindSocialReach:
			reachRows++
			_ = json.Unmarshal(ev.Payload, &reachPayload)
		default:
			drops++
		}
	}
	if profiles != 3 {
		t.Fatalf("profiles = %d, want 3 daily snapshots", profiles)
	}
	if posts != 1 {
		t.Fatalf("posts = %d, want 1 video snapshot", posts)
	}
	if revRows != 1 {
		t.Fatalf("ad_revenue rows = %d, want 1 settled day (2026-12-08)", revRows)
	}
	if reachRows != 1 {
		t.Fatalf("social_reach rows = %d, want 1 parsed reach CSV day", reachRows)
	}
	if drops != 0 {
		t.Fatalf("drops on first poll = %d, want 0 (baseline must not replay)", drops)
	}
	if todayProfile.AvgViewDurationSec != 320 || todayProfile.AvgViewPercentage != 47.0 {
		t.Fatalf("unexpected retention on todayProfile: avd=%v pct=%v", todayProfile.AvgViewDurationSec, todayProfile.AvgViewPercentage)
	}
	if todayProfile.SubscriberViews != 950 || todayProfile.NonSubscriberViews != 1950 || len(todayProfile.TrafficSources) != 3 {
		t.Fatalf("unexpected audience split / traffic sources on todayProfile: %+v", todayProfile)
	}
	if vidPost.SubscribersGained != 115 || vidPost.AvgViewDurationSec != 405 || vidPost.WatchHours != 480 || vidPost.Reposts != 62 {
		t.Fatalf("unexpected enriched video post: %+v", vidPost)
	}
	// 50000*0.072 + 10000*0.050 = 3600 + 500 = 4100 clicks across 60000 impressions.
	if reachPayload.ThumbnailImpressions != 60000 || reachPayload.ThumbnailClicks != 4100 || reachPayload.ByVideo["vidBreakout"].Impressions != 50000 {
		t.Fatalf("unexpected reach payload: %+v", reachPayload)
	}
	if todayProfile.WatchHours365d != 3600 {
		t.Fatalf("watch_hours_365d = %v, want 3600 (Shorts excluded)", todayProfile.WatchHours365d)
	}
	if todayProfile.ShortsViews90d != 185000 {
		t.Fatalf("shorts_views_90d = %d, want 185000", todayProfile.ShortsViews90d)
	}
	if todayProfile.Monetized == nil || !*todayProfile.Monetized {
		t.Fatalf("expected monetized=true on today's profile")
	}
	if !revEv.IsLedger || !revEv.Silent || revEv.Quantity != 0 || revEv.Amount != 14.50 || revEv.Currency != "USD" {
		t.Fatalf("unexpected ad_revenue event: %+v", revEv)
	}

	// Second poll on next day: channel crosses 1,000 subscribers, video crosses 10,000 views.
	now = now.AddDate(0, 0, 1)
	subs = "1020"
	videoViews = "12400"

	evs2, _, err := src.Poll(context.Background(), state1)
	if err != nil {
		t.Fatalf("second poll: %v", err)
	}

	var gotMilestone, gotBreakout, gotDay bool
	var reachRows2 int
	for _, ev := range evs2 {
		switch ev.Kind {
		case core.KindFollowersMilestone:
			if ev.Quantity == 1000 {
				gotMilestone = true
			}
		case core.KindPostBreakout:
			if ev.Quantity == 12400 {
				gotBreakout = true
			}
		case core.KindSocialDay:
			if ev.Chest && ev.Day == "2026-12-10" {
				gotDay = true
			}
		case core.KindSocialReach:
			reachRows2++
		}
	}
	if reachRows2 != 0 {
		t.Fatalf("expected already-processed reach report to be skipped on second poll, got %d reach events", reachRows2)
	}
	if !gotMilestone {
		t.Fatalf("expected 1,000-subscriber milestone drop on second poll")
	}
	if !gotBreakout {
		t.Fatalf("expected video breakout drop on second poll")
	}
	if !gotDay {
		t.Fatalf("expected social_day chest drop for 2026-12-10 on second poll")
	}
}

func TestNonMonetizedChannelHandles403Gracefully(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/youtube/v3/channels":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{
						"id":      "UC0000000000000000000001",
						"snippet": map[string]any{"title": "New Creator", "customUrl": "@newcreator"},
						"statistics": map[string]any{
							"viewCount":       "12000",
							"subscriberCount": "340",
							"videoCount":      "9",
						},
					},
				},
			})
		case "/v2/reports":
			if strings.Contains(r.URL.Query().Get("metrics"), "estimatedRevenue") {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error": map[string]any{"message": "Forbidden"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"columnHeaders": []any{
					map[string]any{"name": "day"},
					map[string]any{"name": "views"},
					map[string]any{"name": "estimatedMinutesWatched"},
					map[string]any{"name": "subscribersGained"},
					map[string]any{"name": "subscribersLost"},
				},
				"rows": []any{
					[]any{"2026-12-10", 400, 600, 5, 0},
				},
			})
		case "/v1/jobs":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": "YouTube Reporting API has not been used in project"},
			})
		}
	}))
	defer srv.Close()

	trackPosts := false
	src, err := New(Options{
		Channels: []ChannelConfig{
			{
				ID:          "mine",
				TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "tok"}),
			},
		},
		TrackPosts:       &trackPosts,
		DataBaseURL:      srv.URL + "/youtube/v3",
		AnalyticsBaseURL: srv.URL + "/v2",
		ReportingBaseURL: srv.URL + "/v1",
		Client:           srv.Client(),
		Now:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	// Check returns a core.Warning (not a hard error) when monetary analytics returns 403.
	err = src.Check(context.Background())
	if err == nil || !core.IsWarning(err) {
		t.Fatalf("expected core.Warning from Check on non-monetized channel, got %v", err)
	}

	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll failed on non-monetized channel: %v", err)
	}
	if len(evs) == 0 {
		t.Fatalf("expected profile snapshot event")
	}
	var p core.SocialProfile
	_ = json.Unmarshal(evs[0].Payload, &p)
	if p.Monetized == nil || *p.Monetized {
		t.Fatalf("expected monetized=false on 403 channel, got %v", p.Monetized)
	}
}

func TestAPIKeyPublicModeAndSecretScrubbing(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "super-secret-api-key" {
			http.Error(w, "missing key", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v2/reports" {
			t.Errorf("API key mode must not call YouTube Analytics API")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []any{
				map[string]any{
					"id":      "UC9999999999999999999999",
					"snippet": map[string]any{"title": "Public Channel", "customUrl": "@publicchan"},
					"statistics": map[string]any{
						"viewCount":       "50000",
						"subscriberCount": "1500",
						"videoCount":      "20",
					},
				},
			},
		})
	}))
	defer srv.Close()

	trackPosts := false
	src, err := New(Options{
		APIKey: "super-secret-api-key",
		Channels: []ChannelConfig{
			{ID: "@publicchan"},
		},
		TrackPosts:  &trackPosts,
		DataBaseURL: srv.URL + "/youtube/v3",
		Client:      srv.Client(),
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	evs, _, err := src.Poll(context.Background(), nil)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if len(evs) != 1 || evs[0].Kind != core.KindSocialProfile {
		t.Fatalf("expected 1 social_profile event, got %d", len(evs))
	}

	// Verify secret scrubbing helper never leaks the API key.
	scrubbed := scrubSecrets(
		&urlErr{msg: "Get https://www.googleapis.com/youtube/v3/channels?key=super-secret-api-key: dial tcp failed"},
		"super-secret-api-key",
	)
	if strings.Contains(scrubbed.Error(), "super-secret-api-key") {
		t.Fatalf("API key leaked in error: %v", scrubbed)
	}
}

type urlErr struct{ msg string }

func (e *urlErr) Error() string { return e.msg }
