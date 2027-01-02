package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nickhirras/loot/internal/bosses"
	"github.com/nickhirras/loot/internal/bus"
	"github.com/nickhirras/loot/internal/codex"
	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/core"
	"github.com/nickhirras/loot/internal/demo"
	"github.com/nickhirras/loot/internal/fx"
	"github.com/nickhirras/loot/internal/mysteries"
	"github.com/nickhirras/loot/internal/pipeline"
	"github.com/nickhirras/loot/internal/quests"
	"github.com/nickhirras/loot/internal/rules"
	"github.com/nickhirras/loot/internal/server"
	"github.com/nickhirras/loot/internal/sources/appstore"
	"github.com/nickhirras/loot/internal/sources/crash"
	"github.com/nickhirras/loot/internal/sources/flathub"
	"github.com/nickhirras/loot/internal/sources/github"
	"github.com/nickhirras/loot/internal/sources/googleanalytics"
	"github.com/nickhirras/loot/internal/sources/googleplay"
	"github.com/nickhirras/loot/internal/sources/microsoftstore"
	"github.com/nickhirras/loot/internal/sources/playvitals"
	"github.com/nickhirras/loot/internal/sources/revenuecat"
	"github.com/nickhirras/loot/internal/sources/sentry"
	"github.com/nickhirras/loot/internal/sources/snapcraft"
	"github.com/nickhirras/loot/internal/sources/webhook"
	"github.com/nickhirras/loot/internal/store"
	"github.com/nickhirras/loot/web"
)

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	var (
		configPath = fs.String("config", config.DefaultPath, "path to loot.yaml")
		listen     = fs.String("listen", "", "override listen address, e.g. :8080")
		dataDir    = fs.String("data-dir", "", "override data directory")
		since      = fs.String("since", "", "first-run backfill floor for polling sources (YYYY-MM-DD)")
		dev        = fs.Bool("dev", false, "enable the dev endpoints and UI panel")
		demoMode   = fs.Bool("demo", false, "run on synthetic data in data/demo.db; never touches loot.db")
		demoReset  = fs.Bool("demo-reset", false, "delete data/demo.db before starting (implies --demo)")
		demoPace   = fs.Float64("demo-pace", 0, "how fast demo mode emits events (1 = real time, 5 = five times faster)")
		verbose    = fs.Bool("v", false, "verbose (debug) logging")
	)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: loot serve [flags]\n\nFlags:")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	// --config is "explicit" only when the user actually passed it, so a
	// missing default loot.yaml is fine but a missing named file is an error.
	explicit := flagSet(fs, "config")
	cfg, err := config.Load(*configPath, explicit)
	if err != nil {
		return err
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if *dev {
		cfg.Dev.Enabled = true
	}
	if *demoMode || *demoReset {
		cfg.Demo.Enabled = true
	}
	if *demoPace > 0 {
		cfg.Demo.Pace = *demoPace
	}
	cfg.Since = *since

	if cfg.Demo.Enabled {
		cfg.Funnel.ConversionLabel = "Store button tap"
		if *demoReset {
			if err := removeDemoDB(cfg); err != nil {
				return err
			}
			log.Info("demo database reset", "path", cfg.DemoDBPath())
		}
		log.Info("DEMO MODE — synthetic data in " + cfg.DemoDBPath() + "; your " + cfg.DBPath() + " is untouched")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.ActiveDBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	log.Info("store ready", "path", cfg.ActiveDBPath())

	// The app scope. Demo mode brings its own mapping so its three fictional
	// apps are already products, which is what fills the scope selector on a
	// screenshot; a real Loot uses whatever `apps:` says, and an empty mapping
	// simply makes every app its own product.
	products := cfg.Apps
	if cfg.Demo.Enabled && len(products) == 0 {
		products = demo.Products()
	}

	// Events stored before there was a base amount, but already in the display
	// currency, need no rates to catch up.
	if n, err := st.BackfillAmountBase(ctx, cfg.DisplayCurrency); err != nil {
		return err
	} else if n > 0 {
		log.Info("backfilled base amounts", "events", n, "currency", cfg.DisplayCurrency)
	}

	engine, err := rules.Load(cfg.RulesPath, st)
	if err != nil {
		return err
	}
	engine.SetDisplayCurrency(cfg.DisplayCurrency)
	// A fixed `language` is a statement about the whole dashboard, so new
	// drops are written in it: `loot tail` and the websocket then say the same
	// sentence the page does without negotiating anything. "auto" (or empty)
	// leaves drops in English and translates them per reader instead.
	if lang := strings.TrimSpace(cfg.Language); lang != "" && !strings.EqualFold(lang, "auto") {
		engine.SetLanguage(lang)
		if engine.HasOverlay(lang) {
			log.Info("drops will be written in", "language", lang)
		}
	}
	if cfg.RulesPath != "" {
		log.Info("rules loaded", "path", cfg.RulesPath)
	}

	// Remap at every startup, so editing `apps:` (or `sources.revenuecat.apps`)
	// is the whole of the work: there is no migration to run and no stale
	// app_id or scope to discover a week later.
	rcApps := cfg.RevenueCatApps()
	if n, err := st.RemapRevenueCatApps(ctx, func(app string, payload []byte) string {
		return revenuecat.ResolveApp(rcApps, app, payload)
	}, engine.Rerender); err != nil {
		return err
	} else if n > 0 {
		log.Info("revenuecat apps remapped", "events", n)
	}
	if n, err := st.RemapProducts(ctx, products); err != nil {
		return err
	} else if n > 0 {
		log.Info("products remapped", "events", n, "products", len(products))
	}

	// Demo mode is pinned to the embedded rate snapshot: no fetch, no cache,
	// no network. Two things depend on it. A demo is reproducible — the same
	// seed has to build the same world, and a world whose amount_base came
	// from whatever the ECB published this morning is a different world every
	// day. And a demo is often shown on a laptop with no network at all, where
	// "makes no outbound requests" is a promise worth keeping literally.
	var rateCache fx.RateStore
	if !cfg.Demo.Enabled {
		rateCache = st
	}
	converter := fx.New(fx.Options{
		Base:    cfg.DisplayCurrency,
		Enabled: cfg.FXEnabled() && !cfg.Demo.Enabled,
		Store:   rateCache,
		Logger:  log,
	})
	if !cfg.Demo.Enabled {
		if err := converter.LoadCached(ctx); err != nil {
			log.Warn("could not read cached fx rates", "error", err)
		}
	}
	// Run is a no-op that simply waits for ctx when the converter is disabled,
	// so this is safe to start either way — and in demo mode it is what
	// guarantees the seed below runs against a converter that will never move
	// under it.
	go converter.Run(ctx)

	b := bus.New(256)
	pipe := pipeline.New(st, engine, b, log)
	pipe.DisplayCurrency = cfg.DisplayCurrency
	pipe.Products = products
	pipe.FX = converter
	pipe.ChestEnabled = cfg.ChestEnabled()
	pipe.ChestAutoOpenAfterHours = cfg.ChestAutoOpenAfterHours()
	if cfg.Demo.Enabled {
		// A demo that opens its own chest before anyone arrives has given away
		// the best thing it had to show.
		pipe.ChestEnabled = true
		pipe.ChestAutoOpenAfterHours = 0
	}
	go pipe.RunChestAutoOpen(ctx)

	// Quest 5: goals with windows, and the flagged days that ask why. The
	// quest service ingests its completion drops through the same pipeline as
	// everything else, so a finished quest lands in the feed with a sound.
	questSvc := quests.NewService(st, pipe, b, cfg.DisplayCurrency, log)
	mysterySvc := mysteries.NewService(st, pipe, b, log)
	detector := mysteries.NewDetector(st, b, cfg.DisplayCurrency, log)

	// Quest 6: the Codex. Achievements unlock through the same pipeline as
	// everything else, so a trophy lands in the feed with a sound — and, on a
	// first run over an existing database, in today's chest instead.
	codexSvc := codex.NewService(st, pipe, b, cfg.DisplayCurrency, log)

	// Quest 3: bosses. Crash clusters that broke away from their own baseline,
	// given a name and a health bar. The spawn, the enrage and the kill all
	// travel the same pipeline as a sale, so a boss dying makes the same kind
	// of noise as money arriving — which is the entire point.
	bossSvc := bosses.NewService(st, pipe, b, log)

	// A drop that just pushed a quest over its target — or an achievement over
	// its threshold — should pay out now, not in a minute. Both Triggers only
	// nudge a goroutine, so ingest stays fast.
	pipe.AfterIngest = func(ev core.Event) {
		questSvc.Trigger()
		codexSvc.Trigger()
		// Crash events are silent and never touch a quest or a trophy, so the
		// boss engine is nudged only by the events it can actually act on —
		// which keeps a poll of four hundred crash rows from re-reading the
		// whole codex four hundred times.
		switch ev.Kind {
		case core.KindCrash, core.KindCrashDay, core.KindCrashResolved:
			bossSvc.Trigger()
		}
	}

	var sources []core.Source
	if cfg.Demo.Enabled {
		// Demo mode mounts no real source at all: no credentials are read, no
		// store is polled and /hooks/revenuecat receives nothing. These are
		// labels for the dashboard header, and their Poll returns nothing.
		sources = demo.Sources()

		d := demo.New(st, pipe, cfg.RulesPath, demo.Options{
			Seed: cfg.Demo.Seed,
			Pace: cfg.Demo.Pace,
			Days: cfg.Demo.Days,
		}, log)
		res, err := d.Seed(ctx)
		if err != nil {
			return err
		}
		if res.Generated > 0 {
			log.Info("demo history seeded",
				"days", res.Generated, "from", res.From, "to", res.To,
				"events", res.Events, "drops", res.Drops, "countries", res.Countries,
				"xp", res.XP, "took", res.Took.Round(time.Millisecond).String())
		}
		go d.Run(ctx)

		// A demo should open on a board with quests already in progress and a
		// few open questions about the history it just invented.
		if err := questSvc.Startup(ctx); err != nil {
			log.Warn("demo quest generation failed", "error", err)
		}
		if found, err := detector.Run(ctx); err != nil {
			log.Warn("demo mystery detection failed", "error", err)
		} else if len(found) > 0 {
			log.Info("demo mysteries found", "count", len(found))
		}
		// And a Codex with trophies already on the wall, dated to the days the
		// invented history actually earned them. Their drops go into today's
		// chest, so the demo opens with something to unwrap rather than with
		// fifteen achievement sounds firing at once.
		if res, err := codexSvc.Evaluate(ctx); err != nil {
			log.Warn("demo codex evaluation failed", "error", err)
		} else if len(res.Unlocked) > 0 {
			log.Info("demo achievements unlocked", "count", len(res.Unlocked), "backfilled", res.Backfilled)
		}
		// And a boss fight already in progress, plus one the demo world won
		// last month — a Quests tab with an empty Boss fights section would
		// undersell the best thing on it.
		if res, err := bossSvc.Evaluate(ctx); err != nil {
			log.Warn("demo boss evaluation failed", "error", err)
		} else if res.Changed() {
			log.Info("demo bosses evaluated",
				"spawned", len(res.Spawned), "slain", len(res.Slain), "faded", len(res.Faded))
		}
	}
	if !cfg.Demo.Enabled && (cfg.RevenueCatEnabled() || cfg.RevenueCatPollingConfigured()) {
		rc, err := newRevenueCat(cfg, log)
		if err != nil {
			log.Warn("revenuecat source unavailable", "error", err)
		} else {
			sources = append(sources, rc)
			if cfg.RevenueCatEnabled() && cfg.Sources.RevenueCat.Secret == "" {
				log.Warn("revenuecat webhook has no secret; anyone who can reach /hooks/revenuecat can post drops")
			}
			if len(rc.Projects) > 0 {
				log.Info("revenuecat overview and chart polling configured", "projects", len(rc.Projects))
			}
		}
	}
	if !cfg.Demo.Enabled && len(cfg.Sources.Flathub.Apps) > 0 {
		sources = append(sources, flathub.New(
			cfg.Sources.Flathub.Apps,
			cfg.Sources.Flathub.BackfillDays,
			cfg.Since,
			log,
		))
		log.Info("flathub source configured",
			"apps", cfg.Sources.Flathub.Apps, "backfill_days", cfg.Sources.Flathub.BackfillDays)
	}
	if !cfg.Demo.Enabled && cfg.Sources.AppStore.Configured() {
		src, err := appstore.New(cfg.Sources.AppStore, log)
		if err != nil {
			// A source that cannot start is worth a loud warning, not a dead
			// dashboard: everything else still works without it.
			log.Warn("app store connect source unavailable", "error", err)
		} else {
			src.Since = cfg.Since
			sources = append(sources, src)
			log.Info("app store connect source configured",
				"vendor", cfg.Sources.AppStore.VendorNumber,
				"backfill_days", cfg.Sources.AppStore.BackfillDays)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.GooglePlay.Configured() {
		src, err := googleplay.New(cfg.Sources.GooglePlay, log)
		if err != nil {
			log.Warn("google play source unavailable", "error", err)
		} else {
			src.EarningsMonths, err = st.PlaySalesMonths(ctx)
			if err != nil {
				log.Warn("could not identify historical Play sales months", "error", err)
			}
			sources = append(sources, src)
			log.Info("google play source configured",
				"bucket", src.Bucket,
				"packages", cfg.Sources.GooglePlay.Packages,
				"backfill_months", src.BackfillMonths)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.MicrosoftStore.Configured() {
		src, err := microsoftstore.New(cfg.Sources.MicrosoftStore, log)
		if err != nil {
			log.Warn("microsoft store source unavailable", "error", err)
		} else {
			src.Since = cfg.Since
			sources = append(sources, src)
			log.Info("microsoft store source configured", "apps", cfg.Sources.MicrosoftStore.Apps)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.Snapcraft.Configured() {
		src, err := snapcraft.New(cfg.Sources.Snapcraft, log)
		if err != nil {
			log.Warn("snapcraft source unavailable", "error", err)
		} else {
			src.Since = cfg.Since
			sources = append(sources, src)
			log.Info("snapcraft source configured", "snaps", cfg.Sources.Snapcraft.Snaps)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.GitHub.Configured() {
		src, err := github.New(cfg.Sources.GitHub, log)
		if err != nil {
			log.Warn("github source unavailable", "error", err)
		} else {
			src.Since = cfg.Since
			sources = append(sources, src)
			log.Info("github source configured", "repos", cfg.Sources.GitHub.Repos)
		}
	}
	if !cfg.Demo.Enabled && cfg.PlayVitalsConfigured() {
		src, err := playvitals.New(cfg.Sources.PlayVitals,
			cfg.Sources.GooglePlay.ServiceAccountJSONPath, cfg.PlayVitalsPackages(), log)
		if err != nil {
			log.Warn("play vitals source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("play vitals source configured",
				"packages", src.Packages, "backfill_days", src.BackfillDays)
		}
	}
	if !cfg.Demo.Enabled && cfg.GoogleAnalyticsConfigured() {
		src, err := googleanalytics.New(cfg.Sources.GoogleAnalytics, cfg.GoogleAnalyticsServiceAccountPath(), log)
		if err != nil {
			log.Warn("google analytics source unavailable", "error", err)
		} else {
			src.Since = cfg.Since
			sources = append(sources, src)
			log.Info("google analytics source configured",
				"properties", len(src.Properties), "window_days", src.WindowDays)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.MetaAds.Configured() {
		src, err := newMetaAds(cfg.Sources.MetaAds, log)
		if err != nil {
			log.Warn("meta ads source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("meta ads source configured", "app", cfg.Sources.MetaAds.App,
				"pixel", cfg.Sources.MetaAds.PixelID != "",
				"conversion_actions", len(cfg.Sources.MetaAds.ConversionActions))
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.CloudflareAnalytics.Configured() {
		src, err := newCloudflareAnalytics(cfg.Sources.CloudflareAnalytics, log)
		if err != nil {
			log.Warn("cloudflare analytics source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("cloudflare analytics source configured", "app", cfg.Sources.CloudflareAnalytics.App)
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.X.Configured() {
		src, err := newX(cfg.Sources.X, log)
		if err != nil {
			log.Warn("x source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("x source configured", "accounts", cfg.Sources.X.Accounts)
		}
	}
	if !cfg.Demo.Enabled && cfg.InstagramConfigured() {
		src, err := newInstagram(cfg, log)
		if err != nil {
			log.Warn("instagram source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("instagram source configured", "accounts", socialTargetIDs(cfg.Sources.Instagram.Accounts))
		}
	}
	if !cfg.Demo.Enabled && cfg.FacebookConfigured() {
		src, err := newFacebook(cfg, log)
		if err != nil {
			log.Warn("facebook source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("facebook source configured", "pages", socialTargetIDs(cfg.Sources.Facebook.Pages))
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.YouTube.Configured() {
		src, err := newYouTube(cfg.Sources.YouTube, log)
		if err != nil {
			log.Warn("youtube source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("youtube source configured", "channels", youtubeChannelIDs(cfg.Sources.YouTube.Channels))
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.Threads.Configured() {
		src, err := newThreads(cfg.Sources.Threads, log)
		if err != nil {
			log.Warn("threads source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("threads source configured", "accounts", socialTargetIDs(cfg.Sources.Threads.Accounts))
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.TikTok.Configured() {
		src, err := newTikTok(cfg.Sources.TikTok, log)
		if err != nil {
			log.Warn("tiktok source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("tiktok source configured", "accounts", tiktokAccountCount(cfg.Sources.TikTok))
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.Sentry.Enabled {
		src, err := sentry.New(cfg.Sources.Sentry, log)
		if err != nil {
			log.Warn("sentry source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("sentry webhook configured at POST /hooks/sentry")
			if cfg.Sources.Sentry.ClientSecret == "" {
				log.Warn("sentry webhook has no client_secret; deliveries to /hooks/sentry are unverified")
			}
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.Crash.Enabled {
		src, err := crash.New(cfg.Sources.Crash, log)
		if err != nil {
			log.Warn("crash webhook unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("crash webhook configured at POST /hooks/crash")
			if cfg.Sources.Crash.Secret == "" {
				log.Warn("crash webhook has no secret; anyone who can reach /hooks/crash can spawn bosses")
			}
		}
	}
	if !cfg.Demo.Enabled && cfg.Sources.Webhook.Enabled {
		src, err := webhook.New(cfg.Sources.Webhook, log)
		if err != nil {
			log.Warn("webhook source unavailable", "error", err)
		} else {
			sources = append(sources, src)
			log.Info("generic webhook configured at POST /hooks/webhook")
			if cfg.Sources.Webhook.Secret == "" {
				log.Warn("generic webhook has no secret; anyone who can reach /hooks/webhook can post drops")
			}
		}
	}
	if len(sources) == 0 {
		log.Warn("no sources configured; see configs/loot.example.yaml")
	}

	sched := pipeline.NewScheduler(pipe, st, sources, log)
	// Quests are generated against the history a first run has actually
	// fetched, never against the empty database that exists a second after
	// boot — otherwise the backfill that lands next completes them instantly.
	// Demo mode seeds its own history before this point, and its sources never
	// poll, so the channel is already closed by the time anyone waits on it.
	questSvc.ReadyWhen = sched.FirstRoundDone()
	go sched.Run(ctx)
	go questSvc.Run(ctx)
	go detector.RunLoop(ctx)
	go codexSvc.Run(ctx)
	go bossSvc.Run(ctx)

	// Validate website login and API token files up front so a typo fails at
	// startup instead of answering 503 on the first request.
	if cfg.Auth.Configured() {
		webAuth, err := cfg.Auth.Resolve()
		if err != nil {
			return err
		}
		log.Info("website login enabled",
			"username_required", webAuth.Username != "",
			"session_ttl", webAuth.SessionTTL.String())
	}
	if cfg.API.Configured() {
		readToks, writeToks, err := cfg.API.Resolve()
		if err != nil {
			return err
		}
		if len(readToks) > 0 || len(writeToks) > 0 {
			log.Info("api token authentication enabled",
				"read_tokens", len(readToks), "write_tokens", len(writeToks))
		}
	}

	// The server resolves products for the rows that have no product column of
	// their own (bosses, mysteries) and lists the scope selector's options.
	cfg.Apps = products

	srv := server.New(cfg, st, b, pipe, sources, web.DistFS(), log)
	srv.Version = version
	srv.Quests = questSvc
	srv.Mysteries = mysterySvc
	srv.Codex = codexSvc
	srv.Bosses = bossSvc
	srv.Rules = engine
	// A spawn or a kill invalidates the board's memo for the same reason an
	// unlock invalidates the wall's: the nudge and the stale answer would
	// otherwise race, and the page would redraw a boss that is already dead.
	bossSvc.OnChange = srv.InvalidateBosses
	// An unlock invalidates the wall's memo, so the refetch its websocket nudge
	// provokes cannot be answered with a board from before the trophy.
	codexSvc.OnChange = srv.InvalidateCodex
	if !cfg.Demo.Enabled {
		go srv.RunRadar(ctx)
	}
	go srv.RunNotifications(ctx)
	return srv.ListenAndServe(ctx)
}

// removeDemoDB deletes the demo database and its write-ahead log. It asks no
// questions: demo data is generated, and the real database is a different file
// that this function cannot name.
func removeDemoDB(cfg config.Config) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(cfg.DemoDBPath() + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", cfg.DemoDBPath()+suffix, err)
		}
	}
	return nil
}

// newRevenueCat constructs the RevenueCat source, loading the optional v2 API
// key when overview and chart polling is configured.
func newRevenueCat(cfg config.Config, log *slog.Logger) (*revenuecat.Source, error) {
	rc := revenuecat.New(cfg.Sources.RevenueCat.Secret, log)
	rc.Apps = cfg.RevenueCatApps()
	rc.IncludeSandbox = cfg.Sources.RevenueCat.IncludeSandbox
	if cfg.RevenueCatPollingConfigured() {
		key, err := config.Secret(cfg.Sources.RevenueCat.APIKey, cfg.Sources.RevenueCat.APIKeyPath)
		if err != nil {
			return nil, fmt.Errorf("revenuecat api_key: %w", err)
		}
		rc.APIKey = key
		rc.PollEvery = cfg.Sources.RevenueCat.PollInterval
		for _, p := range cfg.Sources.RevenueCat.Projects {
			rc.Projects = append(rc.Projects, revenuecat.Project{ID: p.ID, App: p.App})
		}
	}
	return rc, nil
}

// flagSet reports whether the named flag was actually provided on the command
// line, as opposed to sitting at its default.
func flagSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}
