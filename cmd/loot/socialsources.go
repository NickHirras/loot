package main

import (
	"fmt"
	"log/slog"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/sources/facebook"
	"github.com/nickhirras/loot/internal/sources/instagram"
	xsource "github.com/nickhirras/loot/internal/sources/x"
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
