package main

import (
	"fmt"
	"log/slog"

	"github.com/nickhirras/loot/internal/config"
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
