package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nickhirras/loot/internal/config"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "loot.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestDefaults(t *testing.T) {
	cfg, err := config.Load("does-not-exist.yaml", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Errorf("listen = %q", cfg.Listen)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("data_dir = %q", cfg.DataDir)
	}
	if cfg.Sources.Flathub.BackfillDays != 7 {
		t.Errorf("backfill_days = %d, want 7", cfg.Sources.Flathub.BackfillDays)
	}
	if !cfg.RevenueCatEnabled() {
		t.Error("revenuecat should be enabled by default")
	}
	if cfg.Dev.Enabled {
		t.Error("dev mode must default to off")
	}
	if cfg.DBPath() != filepath.Join("./data", "loot.db") {
		t.Errorf("db path = %q", cfg.DBPath())
	}
}

func TestMissingExplicitConfigIsAnError(t *testing.T) {
	if _, err := config.Load("nope.yaml", true); err == nil {
		t.Fatal("expected an error when --config names a missing file")
	}
}

func TestLoadFile(t *testing.T) {
	path := writeConfig(t, `
listen: ":9999"
data_dir: /var/lib/loot
dev:
  enabled: true
sources:
  revenuecat:
    secret: hunter2
  flathub:
    apps:
      - org.gnome.Calculator
      - org.example.App
`)

	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Listen != ":9999" || cfg.DataDir != "/var/lib/loot" {
		t.Errorf("cfg = %+v", cfg)
	}
	if !cfg.Dev.Enabled {
		t.Error("dev.enabled was not read")
	}
	if cfg.Sources.RevenueCat.Secret != "hunter2" {
		t.Errorf("secret = %q", cfg.Sources.RevenueCat.Secret)
	}
	if len(cfg.Sources.Flathub.Apps) != 2 {
		t.Errorf("apps = %v", cfg.Sources.Flathub.Apps)
	}
	// Unspecified keys keep their defaults.
	if cfg.Sources.Flathub.BackfillDays != 7 {
		t.Errorf("backfill_days = %d, want the default 7", cfg.Sources.Flathub.BackfillDays)
	}
}

func TestExplicitZeroBackfillIsRespected(t *testing.T) {
	path := writeConfig(t, "sources:\n  flathub:\n    backfill_days: 0\n")
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Sources.Flathub.BackfillDays != 0 {
		t.Fatalf("backfill_days = %d, want 0", cfg.Sources.Flathub.BackfillDays)
	}
}

func TestEnvOverrides(t *testing.T) {
	path := writeConfig(t, "listen: \":9999\"\nsources:\n  flathub:\n    apps: [a.b.C]\n")

	t.Setenv("LOOT_LISTEN", ":7070")
	t.Setenv("LOOT_DATA_DIR", "/tmp/loot-data")
	t.Setenv("LOOT_DEV_ENABLED", "true")
	t.Setenv("LOOT_REVENUECAT_SECRET", "from-env")
	t.Setenv("LOOT_FLATHUB_APPS", "org.one.App, org.two.App")
	t.Setenv("LOOT_FLATHUB_BACKFILL_DAYS", "30")

	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Listen != ":7070" {
		t.Errorf("listen = %q, env should win over the file", cfg.Listen)
	}
	if cfg.DataDir != "/tmp/loot-data" {
		t.Errorf("data_dir = %q", cfg.DataDir)
	}
	if !cfg.Dev.Enabled {
		t.Error("LOOT_DEV_ENABLED was not applied")
	}
	if cfg.Sources.RevenueCat.Secret != "from-env" {
		t.Errorf("secret = %q", cfg.Sources.RevenueCat.Secret)
	}
	if len(cfg.Sources.Flathub.Apps) != 2 || cfg.Sources.Flathub.Apps[1] != "org.two.App" {
		t.Errorf("apps = %v (comma list should be split and trimmed)", cfg.Sources.Flathub.Apps)
	}
	if cfg.Sources.Flathub.BackfillDays != 30 {
		t.Errorf("backfill_days = %d", cfg.Sources.Flathub.BackfillDays)
	}
}

func TestRevenueCatCanBeDisabled(t *testing.T) {
	path := writeConfig(t, "sources:\n  revenuecat:\n    enabled: false\n")
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.RevenueCatEnabled() {
		t.Fatal("revenuecat should be disabled")
	}
}

func TestBadYAMLIsRejected(t *testing.T) {
	path := writeConfig(t, "listen: [not, a, string]\n")
	if _, err := config.Load(path, true); err == nil {
		t.Fatal("expected an error for malformed YAML")
	}
}

func TestMissingRulesPathIsRejected(t *testing.T) {
	path := writeConfig(t, "rules_path: /nowhere/rules.yaml\n")
	if _, err := config.Load(path, true); err == nil {
		t.Fatal("expected an error when rules_path does not exist")
	}
}

func TestQuest2Defaults(t *testing.T) {
	cfg, err := config.Load("does-not-exist.yaml", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DisplayCurrency != "USD" {
		t.Errorf("display_currency = %q, want USD", cfg.DisplayCurrency)
	}
	if cfg.Language != "" {
		t.Errorf("language = %q, want empty (let the browser choose)", cfg.Language)
	}
	if !cfg.FXEnabled() {
		t.Error("fx should be enabled by default")
	}
	if !cfg.ChestEnabled() {
		t.Error("the chest should be enabled by default")
	}
	if cfg.ChestAutoOpenAfterHours() != 36 {
		t.Errorf("auto_open_after_hours = %d, want 36", cfg.ChestAutoOpenAfterHours())
	}
	if cfg.Sources.AppStore.BackfillDays != 30 {
		t.Errorf("appstore backfill_days = %d, want 30", cfg.Sources.AppStore.BackfillDays)
	}
	if cfg.Sources.GooglePlay.BackfillMonths != 2 {
		t.Errorf("googleplay backfill_months = %d, want 2", cfg.Sources.GooglePlay.BackfillMonths)
	}
	if cfg.Sources.AppStore.Configured() || cfg.Sources.GooglePlay.Configured() {
		t.Error("an empty config must not report a source as configured")
	}
}

func TestLedgerSourceConfig(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "AuthKey_ABC.p8")
	if err := os.WriteFile(key, []byte("-----BEGIN PRIVATE KEY-----"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	sa := filepath.Join(dir, "service-account.json")
	if err := os.WriteFile(sa, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write service account: %v", err)
	}

	path := writeConfig(t, `
display_currency: eur
fx:
  enabled: false
chest:
  enabled: false
  auto_open_after_hours: 0
sources:
  appstore:
    key_id: ABC123
    issuer_id: 11111111-2222-3333-4444-555555555555
    private_key_path: `+key+`
    vendor_number: "80123456"
    apps: ["123456789"]
    backfill_days: 14
  googleplay:
    service_account_json_path: `+sa+`
    bucket: pubsite_prod_rev_01234567890
    packages: ["com.example.app"]
    backfill_months: 3
`)

	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DisplayCurrency != "EUR" {
		t.Errorf("display_currency = %q, want EUR (upper-cased)", cfg.DisplayCurrency)
	}
	if cfg.FXEnabled() {
		t.Error("fx.enabled: false was ignored")
	}
	if cfg.ChestEnabled() {
		t.Error("chest.enabled: false was ignored")
	}
	if cfg.ChestAutoOpenAfterHours() != 0 {
		t.Errorf("auto_open_after_hours = %d, want 0 (explicitly disabled)", cfg.ChestAutoOpenAfterHours())
	}
	if !cfg.Sources.AppStore.Configured() {
		t.Error("appstore should report as configured")
	}
	if !cfg.Sources.GooglePlay.Configured() {
		t.Error("googleplay should report as configured")
	}
	if cfg.Sources.AppStore.BackfillDays != 14 || len(cfg.Sources.AppStore.Apps) != 1 {
		t.Errorf("appstore = %+v", cfg.Sources.AppStore)
	}
	if cfg.Sources.GooglePlay.BackfillMonths != 3 || cfg.Sources.GooglePlay.Bucket == "" {
		t.Errorf("googleplay = %+v", cfg.Sources.GooglePlay)
	}
}

func TestMissingCredentialFileIsAnError(t *testing.T) {
	path := writeConfig(t, `
sources:
  appstore:
    key_id: ABC123
    issuer_id: iss
    private_key_path: /nope/AuthKey.p8
    vendor_number: "80123456"
`)
	if _, err := config.Load(path, true); err == nil {
		t.Fatal("expected an error for a missing private key file")
	}
}

func TestBadDisplayCurrency(t *testing.T) {
	path := writeConfig(t, "display_currency: dollars\n")
	if _, err := config.Load(path, true); err == nil {
		t.Fatal("expected an error for a non ISO 4217 display currency")
	}
}

func TestQuest2EnvOverrides(t *testing.T) {
	t.Setenv("LOOT_DISPLAY_CURRENCY", "gbp")
	t.Setenv("LOOT_FX_ENABLED", "false")
	t.Setenv("LOOT_CHEST_AUTO_OPEN_AFTER_HOURS", "12")
	t.Setenv("LOOT_APPSTORE_VENDOR_NUMBER", "80999999")
	t.Setenv("LOOT_GOOGLEPLAY_BUCKET", "pubsite_prod_rev_9")
	t.Setenv("LOOT_GOOGLEPLAY_PACKAGES", "com.a, com.b")

	cfg, err := config.Load("does-not-exist.yaml", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DisplayCurrency != "GBP" {
		t.Errorf("display_currency = %q", cfg.DisplayCurrency)
	}
	if cfg.FXEnabled() {
		t.Error("LOOT_FX_ENABLED=false was ignored")
	}
	if cfg.ChestAutoOpenAfterHours() != 12 {
		t.Errorf("auto_open_after_hours = %d", cfg.ChestAutoOpenAfterHours())
	}
	if cfg.Sources.AppStore.VendorNumber != "80999999" {
		t.Errorf("vendor = %q", cfg.Sources.AppStore.VendorNumber)
	}
	if len(cfg.Sources.GooglePlay.Packages) != 2 || cfg.Sources.GooglePlay.Packages[1] != "com.b" {
		t.Errorf("packages = %v", cfg.Sources.GooglePlay.Packages)
	}
}

func TestHomeCountryNormalizedAndValidated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "loot.yaml")

	if err := os.WriteFile(path, []byte("home_country: \" us \"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HomeCountry != "US" {
		t.Fatalf("home_country = %q, want US", cfg.HomeCountry)
	}

	// The env override wins, and is normalized the same way.
	t.Setenv("LOOT_HOME_COUNTRY", "nz")
	if cfg, err = config.Load(path, true); err != nil {
		t.Fatalf("load with env: %v", err)
	}
	if cfg.HomeCountry != "NZ" {
		t.Fatalf("home_country = %q, want NZ", cfg.HomeCountry)
	}

	// A country name instead of a code is a typo, not a silent fallback.
	t.Setenv("LOOT_HOME_COUNTRY", "Sweden")
	if _, err := config.Load(path, true); err == nil {
		t.Fatal("want an error for a non ISO 3166-1 alpha-2 home_country")
	}
}

func TestDemoDefaultsOff(t *testing.T) {
	cfg, err := config.Load("does-not-exist.yaml", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Demo.Enabled {
		t.Error("demo mode must default to off")
	}
	if cfg.Demo.Seed != config.DefaultDemoSeed {
		t.Errorf("demo seed = %d, want the default %d", cfg.Demo.Seed, config.DefaultDemoSeed)
	}
	if cfg.Demo.Pace != config.DefaultDemoPace || cfg.Demo.Days != config.DefaultDemoDays {
		t.Errorf("demo pace/days = %v/%d", cfg.Demo.Pace, cfg.Demo.Days)
	}
	if cfg.ActiveDBPath() != cfg.DBPath() {
		t.Errorf("without demo mode the active database is %q, want %q", cfg.ActiveDBPath(), cfg.DBPath())
	}
}

// The single most important property of demo mode: it cannot open the real
// database, because the path it is given is a different file.
func TestDemoUsesItsOwnDatabase(t *testing.T) {
	path := writeConfig(t, `
data_dir: /var/lib/loot
demo:
  enabled: true
  seed: 99
  pace: 5
`)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Demo.Enabled {
		t.Fatal("demo.enabled was not read")
	}
	if cfg.Demo.Seed != 99 || cfg.Demo.Pace != 5 {
		t.Errorf("demo seed/pace = %d/%v", cfg.Demo.Seed, cfg.Demo.Pace)
	}
	if want := filepath.Join("/var/lib/loot", "demo.db"); cfg.ActiveDBPath() != want {
		t.Errorf("active db = %q, want %q", cfg.ActiveDBPath(), want)
	}
	if cfg.ActiveDBPath() == cfg.DBPath() {
		t.Error("demo mode is pointed at the real database")
	}
}

func TestDemoEnvOverrides(t *testing.T) {
	t.Setenv("LOOT_DEMO", "1")
	t.Setenv("LOOT_DEMO_SEED", "1234")
	t.Setenv("LOOT_DEMO_PACE", "2.5")
	t.Setenv("LOOT_DEMO_DAYS", "45")

	cfg, err := config.Load("does-not-exist.yaml", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Demo.Enabled {
		t.Error("LOOT_DEMO=1 did not enable demo mode")
	}
	if cfg.Demo.Seed != 1234 || cfg.Demo.Pace != 2.5 || cfg.Demo.Days != 45 {
		t.Errorf("demo = %+v", cfg.Demo)
	}
	if cfg.ActiveDBPath() != cfg.DemoDBPath() {
		t.Errorf("active db = %q, want the demo database", cfg.ActiveDBPath())
	}
}

// Android vitals deliberately has no credential of its own: the same service
// account that reads the Play reporting bucket reads vitals, so pointing Loot
// at two key files for one Play Console account would be a trap rather than a
// feature.
func TestPlayVitalsBorrowsPlaysCredential(t *testing.T) {
	cfg := config.Default()
	cfg.Sources.PlayVitals.Enabled = true
	cfg.Sources.GooglePlay.Packages = []string{"com.example.one", "com.example.two"}

	if cfg.PlayVitalsConfigured() {
		t.Error("configured without a service-account key")
	}
	cfg.Sources.GooglePlay.ServiceAccountJSONPath = "/tmp/key.json"
	if !cfg.PlayVitalsConfigured() {
		t.Error("not configured with a key and Play's package list")
	}
	if got := cfg.PlayVitalsPackages(); len(got) != 2 || got[0] != "com.example.one" {
		t.Errorf("packages = %v, want Play's list", got)
	}

	// Its own list wins when it has one.
	cfg.Sources.PlayVitals.Packages = []string{"com.example.three"}
	if got := cfg.PlayVitalsPackages(); len(got) != 1 || got[0] != "com.example.three" {
		t.Errorf("packages = %v, want the vitals list", got)
	}

	// Vitals are per app; the API has no "every app" query.
	cfg.Sources.PlayVitals.Packages = nil
	cfg.Sources.GooglePlay.Packages = nil
	if cfg.PlayVitalsConfigured() {
		t.Error("configured with no packages at all")
	}

	// And it stays off until it is asked for: it needs an extra API enabled
	// and an extra Play Console grant, so it cannot be on by default.
	cfg.Sources.PlayVitals.Enabled = false
	cfg.Sources.PlayVitals.Packages = []string{"com.example.one"}
	if cfg.PlayVitalsConfigured() {
		t.Error("configured while disabled")
	}
}

func TestCrashSourceEnv(t *testing.T) {
	t.Setenv("LOOT_PLAYVITALS_ENABLED", "1")
	t.Setenv("LOOT_PLAYVITALS_PACKAGES", "com.a, com.b")
	t.Setenv("LOOT_PLAYVITALS_BACKFILL_DAYS", "45")
	t.Setenv("LOOT_SENTRY_ENABLED", "true")
	t.Setenv("LOOT_SENTRY_CLIENT_SECRET", "s3cr3t")
	t.Setenv("LOOT_CRASH_ENABLED", "yes")
	t.Setenv("LOOT_CRASH_SECRET", "hunter2")

	cfg, err := config.Load("", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Sources.PlayVitals.Enabled || cfg.Sources.PlayVitals.BackfillDays != 45 {
		t.Errorf("playvitals = %+v", cfg.Sources.PlayVitals)
	}
	if got := cfg.Sources.PlayVitals.Packages; len(got) != 2 || got[1] != "com.b" {
		t.Errorf("packages = %v, want the trimmed list", got)
	}
	if !cfg.Sources.Sentry.Enabled || cfg.Sources.Sentry.ClientSecret != "s3cr3t" {
		t.Errorf("sentry = %+v", cfg.Sources.Sentry)
	}
	if !cfg.Sources.Crash.Enabled || cfg.Sources.Crash.Secret != "hunter2" {
		t.Errorf("crash = %+v", cfg.Sources.Crash)
	}
}

func TestLanguageIsTrimmedNotValidated(t *testing.T) {
	path := writeConfig(t, "language: \"  pt-BR  \"\n")
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Language != "pt-BR" {
		t.Errorf("language = %q, want pt-BR", cfg.Language)
	}

	// A tag Loot ships no translation for is not an error: the dashboard falls
	// back to English, which is a better answer than refusing to start.
	path = writeConfig(t, "language: \"kl-GL\"\n")
	if _, err := config.Load(path, true); err != nil {
		t.Errorf("an unknown language tag must not be rejected: %v", err)
	}
}

func TestRevenueCatAppsMergesProductScope(t *testing.T) {
	path := writeConfig(t, `
sources:
  revenuecat:
    apps:
      app_override: "Nistis (iOS)"
apps:
  - name: Nistis
    match:
      revenuecat: ["app5525946104", "appe86fcdfc98", "app_override"]
      googleplay: ["com.nistis.app"]
`)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	apps := cfg.RevenueCatApps()
	if apps["appe86fcdfc98"] != "Nistis" {
		t.Errorf("appe86fcdfc98 = %q, want Nistis from apps.match.revenuecat", apps["appe86fcdfc98"])
	}
	if apps["com.nistis.app"] != "Nistis" {
		t.Errorf("com.nistis.app = %q, want Nistis from reverse-domain package id", apps["com.nistis.app"])
	}
	if apps["app_override"] != "Nistis (iOS)" {
		t.Errorf("app_override = %q, want explicit sources.revenuecat.apps to win", apps["app_override"])
	}
}

func TestInstagramConfigAndMetaAdsTokenFallback(t *testing.T) {
	cfg := config.Default()
	cfg.Sources.Instagram.Accounts = []config.SocialTarget{{ID: "17841400123456789"}}
	if cfg.InstagramConfigured() {
		t.Error("configured without any access token")
	}

	// Falls back to MetaAds token when Instagram omits its own.
	cfg.Sources.MetaAds.AccessToken = "EAA-shared-system-user"
	if !cfg.InstagramConfigured() {
		t.Error("not configured when MetaAds token is available")
	}
	if inline, _ := cfg.InstagramAccessToken(); inline != "EAA-shared-system-user" {
		t.Errorf("fallback token = %q, want MetaAds token", inline)
	}

	// Explicit Instagram token wins over MetaAds.
	cfg.Sources.Instagram.AccessToken = "IGAA-dedicated"
	if inline, _ := cfg.InstagramAccessToken(); inline != "IGAA-dedicated" {
		t.Errorf("explicit token = %q, want IGAA-dedicated", inline)
	}
}

func TestSocialTargetsMixedYAML(t *testing.T) {
	path := writeConfig(t, `
sources:
  instagram:
    access_token: EAA-business-default
    accounts:
      - "17841400111111111"
      - id: "me"
        access_token: IGAA-personal-token
  facebook:
    access_token: EAA-business-default
    pages:
      - "102938475611111"
      - id: "102938475622222"
        access_token: EAA-personal-page-token
`)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.InstagramConfigured() || len(cfg.Sources.Instagram.Accounts) != 2 {
		t.Fatalf("unexpected instagram accounts: %+v", cfg.Sources.Instagram.Accounts)
	}
	if cfg.Sources.Instagram.Accounts[0].ID != "17841400111111111" || cfg.Sources.Instagram.Accounts[0].HasOwnToken() {
		t.Errorf("account 0 unexpected: %+v", cfg.Sources.Instagram.Accounts[0])
	}
	if cfg.Sources.Instagram.Accounts[1].ID != "me" || cfg.Sources.Instagram.Accounts[1].AccessToken != "IGAA-personal-token" {
		t.Errorf("account 1 unexpected: %+v", cfg.Sources.Instagram.Accounts[1])
	}
	if !cfg.FacebookConfigured() || len(cfg.Sources.Facebook.Pages) != 2 {
		t.Fatalf("unexpected facebook pages: %+v", cfg.Sources.Facebook.Pages)
	}
	if cfg.Sources.Facebook.Pages[1].ID != "102938475622222" || cfg.Sources.Facebook.Pages[1].AccessToken != "EAA-personal-page-token" {
		t.Errorf("page 1 unexpected: %+v", cfg.Sources.Facebook.Pages[1])
	}
}

func TestInstagramAndFacebookEnvOverrides(t *testing.T) {
	t.Setenv("LOOT_INSTAGRAM_ACCESS_TOKEN", "IGAA-env-token")
	t.Setenv("LOOT_INSTAGRAM_ACCOUNTS", "me, 17841400123456789")
	t.Setenv("LOOT_INSTAGRAM_API_VERSION", "v27.0")
	t.Setenv("LOOT_INSTAGRAM_TRACK_POSTS", "false")
	t.Setenv("LOOT_INSTAGRAM_POST_WINDOW_DAYS", "21")
	t.Setenv("LOOT_INSTAGRAM_MAX_POSTS_PER_POLL", "40")
	t.Setenv("LOOT_INSTAGRAM_BREAKOUT_IMPRESSIONS", "25000")
	t.Setenv("LOOT_INSTAGRAM_BREAKOUT_BOOKMARKS", "100")
	t.Setenv("LOOT_INSTAGRAM_POLL_INTERVAL", "2h")
	t.Setenv("LOOT_FACEBOOK_ACCESS_TOKEN", "EAA-fb-env")
	t.Setenv("LOOT_FACEBOOK_PAGES", "1001, 1002")
	t.Setenv("LOOT_FACEBOOK_BREAKOUT_IMPRESSIONS", "15000")
	t.Setenv("LOOT_FACEBOOK_POLL_INTERVAL", "4h")

	cfg, err := config.Load("", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	ig := cfg.Sources.Instagram
	if ig.AccessToken != "IGAA-env-token" || len(ig.Accounts) != 2 || ig.Accounts[0].ID != "me" || ig.Accounts[1].ID != "17841400123456789" {
		t.Fatalf("unexpected instagram env config: %+v", ig)
	}
	if ig.TrackPosts == nil || *ig.TrackPosts {
		t.Errorf("track_posts = %v, want false", ig.TrackPosts)
	}
	if ig.PostWindowDays != 21 || ig.MaxPostsPerPoll != 40 || ig.BreakoutImpressions != 25000 || ig.BreakoutBookmarks != 100 || ig.PollInterval.String() != "2h0m0s" {
		t.Errorf("unexpected instagram tuning fields: %+v", ig)
	}
	fb := cfg.Sources.Facebook
	if fb.AccessToken != "EAA-fb-env" || len(fb.Pages) != 2 || fb.Pages[0].ID != "1001" || fb.Pages[1].ID != "1002" {
		t.Fatalf("unexpected facebook env config: %+v", fb)
	}
	if fb.BreakoutImpressions != 15000 || fb.PollInterval.String() != "4h0m0s" {
		t.Errorf("unexpected facebook tuning fields: %+v", fb)
	}
}

func TestYouTubePerChannelAndMixedConfig(t *testing.T) {
	path := writeConfig(t, `
sources:
  youtube:
    client_id: "123.apps.googleusercontent.com"
    client_secret: "secret-abc"
    api_key: "AIza-public-key"
    currency: "USD"
    channels:
      - id: "mine"
        refresh_token: "1//refresh-main"
      - id: "mine"
        refresh_token: "1//refresh-second"
        track_revenue: false
      - "@public_channel"
`)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	yt := cfg.Sources.YouTube
	if !yt.Configured() {
		t.Fatalf("expected youtube to be configured")
	}
	if len(yt.Channels) != 3 {
		t.Fatalf("expected 3 channels, got %d", len(yt.Channels))
	}
	if yt.Channels[0].ID != "mine" || yt.Channels[0].RefreshToken != "1//refresh-main" {
		t.Errorf("channel 0 unexpected: %+v", yt.Channels[0])
	}
	if yt.Channels[1].TrackRevenue == nil || *yt.Channels[1].TrackRevenue {
		t.Errorf("channel 1 track_revenue = %v, want false", yt.Channels[1].TrackRevenue)
	}
	if yt.Channels[2].ID != "@public_channel" || yt.Channels[2].HasOwnRefreshToken() {
		t.Errorf("channel 2 unexpected: %+v", yt.Channels[2])
	}
}

func TestYouTubeEnvOverrides(t *testing.T) {
	t.Setenv("LOOT_YOUTUBE_CLIENT_ID", "cid")
	t.Setenv("LOOT_YOUTUBE_CLIENT_SECRET", "csec")
	t.Setenv("LOOT_YOUTUBE_REFRESH_TOKEN", "rtok")
	t.Setenv("LOOT_YOUTUBE_CHANNELS", "mine, @other")
	t.Setenv("LOOT_YOUTUBE_CURRENCY", "EUR")
	t.Setenv("LOOT_YOUTUBE_TRACK_POSTS", "false")
	t.Setenv("LOOT_YOUTUBE_TRACK_REVENUE", "true")
	t.Setenv("LOOT_YOUTUBE_POST_WINDOW_DAYS", "45")
	t.Setenv("LOOT_YOUTUBE_MAX_POSTS_PER_POLL", "30")
	t.Setenv("LOOT_YOUTUBE_BREAKOUT_VIEWS", "25000")
	t.Setenv("LOOT_YOUTUBE_BACKFILL_DAYS", "120")
	t.Setenv("LOOT_YOUTUBE_POLL_INTERVAL", "2h")

	cfg, err := config.Load("", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	yt := cfg.Sources.YouTube
	if !yt.Configured() || len(yt.Channels) != 2 || yt.Channels[0].ID != "mine" || yt.Channels[1].ID != "@other" {
		t.Fatalf("unexpected youtube env config: %+v", yt)
	}
	if yt.Currency != "EUR" || yt.PostWindowDays != 45 || yt.MaxPostsPerPoll != 30 || yt.BreakoutViews != 25000 || yt.BackfillDays != 120 || yt.PollInterval.String() != "2h0m0s" {
		t.Errorf("unexpected youtube tuning: %+v", yt)
	}
	if yt.TrackPosts == nil || *yt.TrackPosts || yt.TrackRevenue == nil || !*yt.TrackRevenue {
		t.Errorf("unexpected youtube booleans: track_posts=%v track_revenue=%v", yt.TrackPosts, yt.TrackRevenue)
	}
}

func TestThreadsAndTikTokYAMLAndConfigured(t *testing.T) {
	path := writeConfig(t, `
sources:
  threads:
    access_token: TH-default-token
    accounts:
      - "me"
      - id: "25001234567890"
        access_token: TH-second-token
  tiktok:
    client_key: tt-app-key
    client_secret: tt-app-secret
    accounts:
      - id: personal
        refresh_token: rft-personal
      - id: studio
        access_token: act-studio
`)
	cfg, err := config.Load(path, true)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Sources.Threads.Configured() || len(cfg.Sources.Threads.Accounts) != 2 {
		t.Fatalf("unexpected threads config: %+v", cfg.Sources.Threads)
	}
	if cfg.Sources.Threads.Accounts[0].ID != "me" || cfg.Sources.Threads.Accounts[1].AccessToken != "TH-second-token" {
		t.Errorf("unexpected threads accounts: %+v", cfg.Sources.Threads.Accounts)
	}
	if !cfg.Sources.TikTok.Configured() || len(cfg.Sources.TikTok.Accounts) != 2 {
		t.Fatalf("unexpected tiktok config: %+v", cfg.Sources.TikTok)
	}
	if cfg.Sources.TikTok.Accounts[0].RefreshToken != "rft-personal" || cfg.Sources.TikTok.Accounts[1].AccessToken != "act-studio" {
		t.Errorf("unexpected tiktok accounts: %+v", cfg.Sources.TikTok.Accounts)
	}

	// Single-account TikTok shorthand works with refresh_token + client_key + client_secret.
	single := config.Default()
	single.Sources.TikTok.RefreshToken = "rft-only"
	if single.Sources.TikTok.Configured() {
		t.Error("tiktok with refresh_token but no client_key/client_secret should not be configured")
	}
	single.Sources.TikTok.ClientKey = "k"
	single.Sources.TikTok.ClientSecret = "s"
	if !single.Sources.TikTok.Configured() {
		t.Error("tiktok single-account refresh_token + client credentials should be configured")
	}
}

func TestThreadsAndTikTokEnvOverrides(t *testing.T) {
	t.Setenv("LOOT_THREADS_ACCESS_TOKEN", "TH-env")
	t.Setenv("LOOT_THREADS_ACCOUNTS", "me, 123456789")
	t.Setenv("LOOT_THREADS_API_VERSION", "v1.0")
	t.Setenv("LOOT_THREADS_TRACK_POSTS", "false")
	t.Setenv("LOOT_THREADS_POST_WINDOW_DAYS", "21")
	t.Setenv("LOOT_THREADS_MAX_POSTS_PER_POLL", "40")
	t.Setenv("LOOT_THREADS_BREAKOUT_IMPRESSIONS", "25000")
	t.Setenv("LOOT_THREADS_POLL_INTERVAL", "2h")

	t.Setenv("LOOT_TIKTOK_CLIENT_KEY", "ck-env")
	t.Setenv("LOOT_TIKTOK_CLIENT_SECRET", "cs-env")
	t.Setenv("LOOT_TIKTOK_REFRESH_TOKEN", "rft-env")
	t.Setenv("LOOT_TIKTOK_TRACK_POSTS", "true")
	t.Setenv("LOOT_TIKTOK_POST_WINDOW_DAYS", "30")
	t.Setenv("LOOT_TIKTOK_MAX_POSTS_PER_POLL", "50")
	t.Setenv("LOOT_TIKTOK_BREAKOUT_IMPRESSIONS", "50000")
	t.Setenv("LOOT_TIKTOK_POLL_INTERVAL", "4h")

	cfg, err := config.Load("", false)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	th := cfg.Sources.Threads
	if !th.Configured() || th.AccessToken != "TH-env" || len(th.Accounts) != 2 {
		t.Fatalf("unexpected threads env config: %+v", th)
	}
	if th.TrackPosts == nil || *th.TrackPosts || th.PostWindowDays != 21 || th.MaxPostsPerPoll != 40 || th.BreakoutImpressions != 25000 || th.PollInterval.String() != "2h0m0s" {
		t.Errorf("unexpected threads tuning: %+v", th)
	}

	tt := cfg.Sources.TikTok
	if !tt.Configured() || tt.ClientKey != "ck-env" || tt.ClientSecret != "cs-env" || tt.RefreshToken != "rft-env" {
		t.Fatalf("unexpected tiktok env config: %+v", tt)
	}
	if tt.TrackPosts == nil || !*tt.TrackPosts || tt.PostWindowDays != 30 || tt.MaxPostsPerPoll != 50 || tt.BreakoutImpressions != 50000 || tt.PollInterval.String() != "4h0m0s" {
		t.Errorf("unexpected tiktok tuning: %+v", tt)
	}
}
