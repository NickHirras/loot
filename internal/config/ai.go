package config

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
)

// AI controls only user-initiated analysis. The client can choose evidence,
// never the model server or its credentials. An empty provider disables it.
type AI struct {
	Provider    string `yaml:"provider"`
	Model       string `yaml:"model"`
	BaseURL     string `yaml:"base_url"`
	APIKey      string `yaml:"api_key" json:"-"`
	APIKeyPath  string `yaml:"api_key_path" json:"-"`
	AllowRemote bool   `yaml:"allow_remote"`
}

func (a *AI) applyEnv() {
	for key, dest := range map[string]*string{
		"PROVIDER": &a.Provider, "MODEL": &a.Model, "BASE_URL": &a.BaseURL,
		"API_KEY": &a.APIKey, "API_KEY_PATH": &a.APIKeyPath,
	} {
		if v := os.Getenv("LOOT_AI_" + key); v != "" {
			*dest = v
		}
	}
	if v := os.Getenv("LOOT_AI_ALLOW_REMOTE"); v != "" {
		a.AllowRemote = truthy(v)
	}
}

func (a *AI) normalize() error {
	a.Provider = strings.ToLower(strings.TrimSpace(a.Provider))
	a.Model = strings.TrimSpace(a.Model)
	a.BaseURL = strings.TrimRight(strings.TrimSpace(a.BaseURL), "/")
	switch a.Provider {
	case "", "disabled":
		a.Provider = ""
		return nil
	case "ollama":
		if a.BaseURL == "" {
			a.BaseURL = "http://127.0.0.1:11434"
		}
	case "openai-compatible":
		if a.BaseURL == "" {
			a.BaseURL = "http://127.0.0.1:8081/v1"
		}
	default:
		return errors.New("ai.provider must be disabled, ollama or openai-compatible")
	}
	if a.Model == "" {
		return errors.New("ai.model is required when a provider is enabled")
	}
	u, err := url.Parse(a.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("ai.base_url must be an HTTP(S) base with no credentials, query or fragment")
	}
	// Canonicalize localhost rather than relying on DNS resolution.
	if strings.EqualFold(u.Hostname(), "localhost") {
		port := u.Port()
		u.Host = "127.0.0.1"
		if port != "" {
			u.Host = net.JoinHostPort(u.Host, port)
		}
		a.BaseURL = u.String()
	}
	if !net.ParseIP(u.Hostname()).IsLoopback() {
		if !a.AllowRemote || u.Scheme != "https" {
			return errors.New("ai.base_url outside numeric loopback requires HTTPS and ai.allow_remote")
		}
	}
	return nil
}
