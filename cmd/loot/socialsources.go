package main

import (
	"fmt"
	"log/slog"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/sources/facebook"
	"github.com/nickhirras/loot/internal/sources/instagram"
	"github.com/nickhirras/loot/internal/sources/threads"
	"github.com/nickhirras/loot/internal/sources/tiktok"
	xsource "github.com/nickhirras/loot/internal/sources/x"
	"github.com/nickhirras/loot/internal/sources/youtube"
)

func newX(c config.X, log *slog.Logger) (*xsource.Source, error) {
	token, err := config.Secret(c.BearerToken, c.BearerTokenPath)
	if err != nil {
		return nil, fmt.Errorf("bearer token: %w", err)
	}
	return xsource.New(xsource.Options{
		BearerToken:         token,
		Accounts:            c.Accounts,
		PollInterval:        c.PollInterval,
		TrackPosts:          c.TrackPosts,
		PostWindowDays:      c.PostWindowDays,
		MaxPostsPerPoll:     c.MaxPostsPerPoll,
		BreakoutImpressions: c.BreakoutImpressions,
		BreakoutBookmarks:   c.BreakoutBookmarks,
		Logger:              log,
	})
}

func newInstagram(cfg config.Config, log *slog.Logger) (*instagram.Source, error) {
	c := cfg.Sources.Instagram
	inline, path := cfg.InstagramAccessToken()
	token, err := config.Secret(inline, path)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	targets := make([]instagram.AccountConfig, 0, len(c.Accounts))
	for _, a := range c.Accounts {
		var perTok string
		if a.HasOwnToken() {
			perTok, err = config.Secret(a.AccessToken, a.AccessTokenPath)
			if err != nil {
				return nil, fmt.Errorf("account %s access token: %w", a.ID, err)
			}
		}
		targets = append(targets, instagram.AccountConfig{
			ID:          a.ID,
			AccessToken: perTok,
			BaseURL:     a.BaseURL,
		})
	}
	return instagram.New(instagram.Options{
		AccessToken:         token,
		Targets:             targets,
		APIVersion:          c.APIVersion,
		BaseURL:             c.BaseURL,
		PollInterval:        c.PollInterval,
		TrackPosts:          c.TrackPosts,
		PostWindowDays:      c.PostWindowDays,
		MaxPostsPerPoll:     c.MaxPostsPerPoll,
		BreakoutImpressions: c.BreakoutImpressions,
		BreakoutBookmarks:   c.BreakoutBookmarks,
		Logger:              log,
	})
}

func newFacebook(cfg config.Config, log *slog.Logger) (*facebook.Source, error) {
	c := cfg.Sources.Facebook
	inline, path := cfg.FacebookAccessToken()
	token, err := config.Secret(inline, path)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	targets := make([]facebook.PageConfig, 0, len(c.Pages))
	for _, p := range c.Pages {
		var perTok string
		if p.HasOwnToken() {
			perTok, err = config.Secret(p.AccessToken, p.AccessTokenPath)
			if err != nil {
				return nil, fmt.Errorf("page %s access token: %w", p.ID, err)
			}
		}
		targets = append(targets, facebook.PageConfig{
			ID:          p.ID,
			AccessToken: perTok,
			BaseURL:     p.BaseURL,
		})
	}
	return facebook.New(facebook.Options{
		AccessToken:         token,
		Targets:             targets,
		APIVersion:          c.APIVersion,
		BaseURL:             c.BaseURL,
		PollInterval:        c.PollInterval,
		TrackPosts:          c.TrackPosts,
		PostWindowDays:      c.PostWindowDays,
		MaxPostsPerPoll:     c.MaxPostsPerPoll,
		BreakoutImpressions: c.BreakoutImpressions,
		Logger:              log,
	})
}

func socialTargetIDs(targets []config.SocialTarget) []string {
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	return ids
}

func newYouTube(c config.YouTube, log *slog.Logger) (*youtube.Source, error) {
	clientID, err := config.Secret(c.ClientID, c.ClientIDPath)
	if err != nil {
		return nil, fmt.Errorf("client_id: %w", err)
	}
	clientSecret, err := config.Secret(c.ClientSecret, c.ClientSecretPath)
	if err != nil {
		return nil, fmt.Errorf("client_secret: %w", err)
	}
	refreshTok, err := config.Secret(c.RefreshToken, c.RefreshTokenPath)
	if err != nil {
		return nil, fmt.Errorf("refresh_token: %w", err)
	}
	apiKey, err := config.Secret(c.APIKey, c.APIKeyPath)
	if err != nil {
		return nil, fmt.Errorf("api_key: %w", err)
	}

	channels := make([]youtube.ChannelConfig, 0, len(c.Channels))
	for _, ch := range c.Channels {
		var perRefresh, perKey string
		if ch.HasOwnRefreshToken() {
			perRefresh, err = config.Secret(ch.RefreshToken, ch.RefreshTokenPath)
			if err != nil {
				return nil, fmt.Errorf("channel %s refresh_token: %w", ch.ID, err)
			}
		}
		if ch.HasOwnAPIKey() {
			perKey, err = config.Secret(ch.APIKey, ch.APIKeyPath)
			if err != nil {
				return nil, fmt.Errorf("channel %s api_key: %w", ch.ID, err)
			}
		}
		channels = append(channels, youtube.ChannelConfig{
			ID:           ch.ID,
			RefreshToken: perRefresh,
			APIKey:       perKey,
			TrackRevenue: ch.TrackRevenue,
			TrackReach:   ch.TrackReach,
		})
	}

	return youtube.New(youtube.Options{
		ClientID:        clientID,
		ClientSecret:    clientSecret,
		RefreshToken:    refreshTok,
		APIKey:          apiKey,
		Channels:        channels,
		Currency:        c.Currency,
		TrackPosts:      c.TrackPosts,
		TrackRevenue:    c.TrackRevenue,
		TrackReach:      c.TrackReach,
		PostWindowDays:  c.PostWindowDays,
		MaxPostsPerPoll: c.MaxPostsPerPoll,
		BreakoutViews:   c.BreakoutViews,
		BackfillDays:    c.BackfillDays,
		PollInterval:    c.PollInterval,
		Logger:          log,
	})
}

func youtubeChannelIDs(channels []config.YouTubeChannel) []string {
	ids := make([]string, 0, len(channels))
	for _, ch := range channels {
		ids = append(ids, ch.ID)
	}
	return ids
}

func newThreads(c config.Threads, log *slog.Logger) (*threads.Source, error) {
	token, err := config.Secret(c.AccessToken, c.AccessTokenPath)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	targets := make([]threads.AccountConfig, 0, len(c.Accounts))
	for _, a := range c.Accounts {
		var perTok string
		if a.HasOwnToken() {
			perTok, err = config.Secret(a.AccessToken, a.AccessTokenPath)
			if err != nil {
				return nil, fmt.Errorf("account %s access token: %w", a.ID, err)
			}
		}
		targets = append(targets, threads.AccountConfig{
			ID:          a.ID,
			AccessToken: perTok,
			BaseURL:     a.BaseURL,
		})
	}
	return threads.New(threads.Options{
		AccessToken:         token,
		Targets:             targets,
		APIVersion:          c.APIVersion,
		BaseURL:             c.BaseURL,
		PollInterval:        c.PollInterval,
		TrackPosts:          c.TrackPosts,
		PostWindowDays:      c.PostWindowDays,
		MaxPostsPerPoll:     c.MaxPostsPerPoll,
		BreakoutImpressions: c.BreakoutImpressions,
		Logger:              log,
	})
}

func newTikTok(c config.TikTok, log *slog.Logger) (*tiktok.Source, error) {
	clientKey, err := config.Secret(c.ClientKey, c.ClientKeyPath)
	if err != nil {
		return nil, fmt.Errorf("client key: %w", err)
	}
	clientSecret, err := config.Secret(c.ClientSecret, c.ClientSecretPath)
	if err != nil {
		return nil, fmt.Errorf("client secret: %w", err)
	}
	accessToken, err := config.Secret(c.AccessToken, c.AccessTokenPath)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	refreshToken, err := config.Secret(c.RefreshToken, c.RefreshTokenPath)
	if err != nil {
		return nil, fmt.Errorf("refresh token: %w", err)
	}

	targets := make([]tiktok.AccountConfig, 0, len(c.Accounts))
	for _, a := range c.Accounts {
		var perAccess, perRefresh, perKey, perSecret string
		if a.AccessToken != "" || a.AccessTokenPath != "" {
			perAccess, err = config.Secret(a.AccessToken, a.AccessTokenPath)
			if err != nil {
				return nil, fmt.Errorf("account %s access token: %w", a.ID, err)
			}
		}
		if a.RefreshToken != "" || a.RefreshTokenPath != "" {
			perRefresh, err = config.Secret(a.RefreshToken, a.RefreshTokenPath)
			if err != nil {
				return nil, fmt.Errorf("account %s refresh token: %w", a.ID, err)
			}
		}
		if a.ClientKey != "" || a.ClientKeyPath != "" {
			perKey, err = config.Secret(a.ClientKey, a.ClientKeyPath)
			if err != nil {
				return nil, fmt.Errorf("account %s client key: %w", a.ID, err)
			}
		}
		if a.ClientSecret != "" || a.ClientSecretPath != "" {
			perSecret, err = config.Secret(a.ClientSecret, a.ClientSecretPath)
			if err != nil {
				return nil, fmt.Errorf("account %s client secret: %w", a.ID, err)
			}
		}
		targets = append(targets, tiktok.AccountConfig{
			ID:           a.ID,
			AccessToken:  perAccess,
			RefreshToken: perRefresh,
			ClientKey:    perKey,
			ClientSecret: perSecret,
			BaseURL:      a.BaseURL,
		})
	}

	return tiktok.New(tiktok.Options{
		ClientKey:           clientKey,
		ClientSecret:        clientSecret,
		AccessToken:         accessToken,
		RefreshToken:        refreshToken,
		Targets:             targets,
		BaseURL:             c.BaseURL,
		PollInterval:        c.PollInterval,
		TrackPosts:          c.TrackPosts,
		PostWindowDays:      c.PostWindowDays,
		MaxPostsPerPoll:     c.MaxPostsPerPoll,
		BreakoutImpressions: c.BreakoutImpressions,
		Logger:              log,
	})
}

func tiktokAccountCount(c config.TikTok) int {
	if len(c.Accounts) > 0 {
		return len(c.Accounts)
	}
	if c.Configured() {
		return 1
	}
	return 0
}
