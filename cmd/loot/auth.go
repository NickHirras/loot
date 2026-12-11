package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"

	"github.com/nickhirras/loot/internal/config"
	"github.com/nickhirras/loot/internal/sources/youtube"
)

const authUsage = `Usage:
  loot auth hash    [--cost 12]       Hash a password with bcrypt for auth.password_hash
  loot auth token   [--prefix …]      Generate a random API token for api.read_tokens / write_tokens
  loot auth youtube [flags]           Run Google OAuth 2.0 loopback flow to get a YouTube refresh token

Examples:
  echo -n 'my-secret-password' | loot auth hash > /etc/loot/auth-password-hash.txt
  loot auth token >> /etc/loot/api-read-tokens.txt
  loot auth youtube --config loot.yaml --out /etc/loot/youtube-refresh-token
`

func runAuth(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(authUsage)
		return nil
	}
	sub := args[0]
	args = args[1:]

	switch sub {
	case "hash":
		return runAuthHash(args)
	case "token":
		return runAuthToken(args)
	case "youtube":
		return runAuthYouTube(args)
	default:
		return fmt.Errorf("unknown auth command %q\n\n%s", sub, authUsage)
	}
}

func runAuthHash(args []string) error {
	fs := flag.NewFlagSet("auth hash", flag.ExitOnError)
	cost := fs.Int("cost", 12, "bcrypt cost factor (10-14)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *cost < bcrypt.MinCost || *cost > bcrypt.MaxCost {
		return fmt.Errorf("cost must be between %d and %d", bcrypt.MinCost, bcrypt.MaxCost)
	}

	fi, err := os.Stdin.Stat()
	if err != nil {
		return err
	}
	var password string
	if (fi.Mode() & os.ModeCharDevice) != 0 {
		fmt.Fprint(os.Stderr, "Password: ")
		line, rerr := bufio.NewReader(os.Stdin).ReadString('\n')
		if rerr != nil && rerr != io.EOF {
			return rerr
		}
		password = strings.TrimRight(line, "\r\n")
	} else {
		data, rerr := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if rerr != nil {
			return rerr
		}
		password = strings.TrimRight(string(data), "\r\n")
	}
	if password == "" {
		return fmt.Errorf("password must not be empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), *cost)
	if err != nil {
		return err
	}
	fmt.Println(string(hash))
	return nil
}

func runAuthToken(args []string) error {
	fs := flag.NewFlagSet("auth token", flag.ExitOnError)
	prefix := fs.String("prefix", "loot_", "token prefix")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return err
	}
	fmt.Println(*prefix + base64.RawURLEncoding.EncodeToString(buf[:]))
	return nil
}

func runAuthYouTube(args []string) error {
	fs := flag.NewFlagSet("auth youtube", flag.ExitOnError)
	cfgPath := fs.String("config", "loot.yaml", "path to loot.yaml (used to read client_id / client_secret when flags are omitted)")
	clientIDFlag := fs.String("client-id", "", "Google OAuth 2.0 client ID (overrides config / LOOT_YOUTUBE_CLIENT_ID)")
	clientSecretFlag := fs.String("client-secret", "", "Google OAuth 2.0 client secret (overrides config / LOOT_YOUTUBE_CLIENT_SECRET)")
	port := fs.Int("port", 0, "local loopback port for the OAuth redirect (0 picks a free port)")
	outPath := fs.String("out", "", "write the refresh token to this file (0600) instead of printing to stdout")
	noMonetary := fs.Bool("no-monetary", false, "omit yt-analytics-monetary.readonly scope (growth & watch hours only)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	clientID := strings.TrimSpace(*clientIDFlag)
	clientSecret := strings.TrimSpace(*clientSecretFlag)

	if clientID == "" || clientSecret == "" {
		cfg, err := config.Load(*cfgPath, false)
		if err != nil {
			return fmt.Errorf("load config %s: %w", *cfgPath, err)
		}
		if clientID == "" {
			if id, err := config.Secret(cfg.Sources.YouTube.ClientID, cfg.Sources.YouTube.ClientIDPath); err == nil {
				clientID = id
			}
		}
		if clientSecret == "" {
			if sec, err := config.Secret(cfg.Sources.YouTube.ClientSecret, cfg.Sources.YouTube.ClientSecretPath); err == nil {
				clientSecret = sec
			}
		}
	}

	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("client_id and client_secret are required (pass --client-id/--client-secret, set LOOT_YOUTUBE_CLIENT_ID/LOOT_YOUTUBE_CLIENT_SECRET, or configure sources.youtube in %s)", *cfgPath)
	}

	scopes := make([]string, 0, len(youtube.OAuthScopes))
	for _, sc := range youtube.OAuthScopes {
		if *noMonetary && strings.Contains(sc, "monetary") {
			continue
		}
		scopes = append(scopes, sc)
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return fmt.Errorf("listen on loopback: %w", err)
	}
	defer ln.Close()

	addr := ln.Addr().(*net.TCPAddr)
	redirectURL := fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)

	oauthCfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Scopes:       scopes,
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL: youtube.DefaultTokenURL,
		},
	}

	var stateBuf [24]byte
	if _, err := rand.Read(stateBuf[:]); err != nil {
		return err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBuf[:])
	verifier := oauth2.GenerateVerifier()

	authURL := oauthCfg.AuthCodeURL(
		state,
		oauth2.AccessTypeOffline,
		oauth2.ApprovalForce,
		oauth2.S256ChallengeOption(verifier),
	)

	type callbackResult struct {
		code string
		err  error
	}
	resCh := make(chan callbackResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errCode := q.Get("error"); errCode != "" {
			desc := q.Get("error_description")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, "<h2>YouTube authorization failed</h2><p>%s: %s</p>", html.EscapeString(errCode), html.EscapeString(desc))
			select {
			case resCh <- callbackResult{err: fmt.Errorf("oauth error: %s (%s)", errCode, desc)}:
			default:
			}
			return
		}
		if q.Get("state") != state {
			http.Error(w, "invalid OAuth state", http.StatusBadRequest)
			select {
			case resCh <- callbackResult{err: fmt.Errorf("oauth state mismatch")}:
			default:
			}
			return
		}
		code := q.Get("code")
		if code == "" {
			http.Error(w, "missing authorization code", http.StatusBadRequest)
			select {
			case resCh <- callbackResult{err: fmt.Errorf("missing authorization code")}:
			default:
			}
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<h2>YouTube authorized for Loot</h2><p>You can close this tab and return to your terminal.</p>")
		select {
		case resCh <- callbackResult{code: code}:
		default:
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	fmt.Fprintln(os.Stderr, "Open this URL in your browser and select the YouTube channel (or Brand Account) you want Loot to track:")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, authURL)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stderr, "Waiting for callback on %s (Ctrl-C to cancel)...\n", redirectURL)

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var cb callbackResult
	select {
	case cb = <-resCh:
	case <-sigCtx.Done():
		return fmt.Errorf("cancelled")
	case <-time.After(5 * time.Minute):
		return fmt.Errorf("timed out waiting for OAuth callback")
	}
	if cb.err != nil {
		return cb.err
	}

	exCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	tok, err := oauthCfg.Exchange(exCtx, cb.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return fmt.Errorf("exchange authorization code: %w", err)
	}
	if strings.TrimSpace(tok.RefreshToken) == "" {
		return fmt.Errorf("Google returned no refresh_token; revoke Loot's access in Google Account permissions and re-run")
	}

	// Best-effort lookup of the authorized channel so the user knows which
	// Google/Brand Account this token belongs to.
	if title, handle, id := lookupAuthorizedYouTubeChannel(exCtx, oauthCfg.Client(exCtx, tok)); id != "" {
		if handle != "" {
			fmt.Fprintf(os.Stderr, "\nAuthorized YouTube channel: %s (%s, %s)\n", title, handle, id)
		} else {
			fmt.Fprintf(os.Stderr, "\nAuthorized YouTube channel: %s (%s)\n", title, id)
		}
	}

	if p := strings.TrimSpace(*outPath); p != "" {
		if dir := filepath.Dir(p); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return fmt.Errorf("create directory %s: %w", dir, err)
			}
		}
		if err := os.WriteFile(p, []byte(tok.RefreshToken+"\n"), 0o600); err != nil {
			return fmt.Errorf("write refresh token to %s: %w", p, err)
		}
		fmt.Fprintf(os.Stderr, "Saved refresh token to %s (mode 0600)\n", p)
		return nil
	}

	fmt.Println(tok.RefreshToken)
	return nil
}

func lookupAuthorizedYouTubeChannel(ctx context.Context, httpClient *http.Client) (title, handle, id string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, youtube.DefaultDataBaseURL+"/channels?part=snippet&mine=true", nil)
	if err != nil {
		return "", "", ""
	}
	resp, err := httpClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return "", "", ""
	}
	defer resp.Body.Close()

	var body struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title     string `json:"title"`
				CustomURL string `json:"customUrl"`
			} `json:"snippet"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || len(body.Items) == 0 {
		return "", "", ""
	}
	return body.Items[0].Snippet.Title, body.Items[0].Snippet.CustomURL, body.Items[0].ID
}
