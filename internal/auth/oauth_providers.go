package auth

import (
	"sync"

	"golang.org/x/oauth2"
)

// OAuthProviders holds the Google and Microsoft sign-in keys this server uses.
// It starts from the environment and is read on every sign-in, so the setup
// page can add a provider to the running server. A provider whose keys came
// from the environment keeps them: the environment wins.
type OAuthProviders struct {
	redirectBase string

	mu      sync.RWMutex
	configs map[string]*oauth2.Config // by SignInGoogle / SignInMicrosoft; nil = off
	fromEnv map[string]bool
}

// NewOAuthProviders builds the holder from the environment's keys.
// redirectBase is the origin registered with the providers (OAuthRelay).
func NewOAuthProviders(redirectBase, googleID, googleSecret, microsoftID, microsoftSecret string) *OAuthProviders {
	p := &OAuthProviders{redirectBase: redirectBase, configs: map[string]*oauth2.Config{}, fromEnv: map[string]bool{}}
	p.configs[SignInGoogle] = GoogleOAuthConfig(googleID, googleSecret, redirectBase)
	p.configs[SignInMicrosoft] = MicrosoftOAuthConfig(microsoftID, microsoftSecret, redirectBase)
	p.fromEnv[SignInGoogle] = googleID != ""
	p.fromEnv[SignInMicrosoft] = microsoftID != ""
	return p
}

// Google is the Google config, or nil when Google sign-in is off.
func (p *OAuthProviders) Google() *oauth2.Config { return p.get(SignInGoogle) }

// Microsoft is the Microsoft config, or nil when Microsoft sign-in is off.
func (p *OAuthProviders) Microsoft() *oauth2.Config { return p.get(SignInMicrosoft) }

// Enabled reports whether provider (SignInGoogle or SignInMicrosoft) has keys.
func (p *OAuthProviders) Enabled(provider string) bool { return p.get(provider) != nil }

// FromEnv reports whether provider's keys came from the environment.
func (p *OAuthProviders) FromEnv(provider string) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.fromEnv[provider]
}

// keys returns provider's client ID and secret, or "" when it is off.
func (p *OAuthProviders) keys(provider string) (id, secret string) {
	if cfg := p.get(provider); cfg != nil {
		return cfg.ClientID, cfg.ClientSecret
	}
	return "", ""
}

// RedirectURL is the address to register in provider's console.
func (p *OAuthProviders) RedirectURL(provider string) string {
	if provider == SignInMicrosoft {
		return p.redirectBase + microsoftCallbackPath
	}
	return p.redirectBase + googleCallbackPath
}

// set gives provider new keys in this process.
func (p *OAuthProviders) set(provider, clientID, clientSecret string) {
	cfg := GoogleOAuthConfig(clientID, clientSecret, p.redirectBase)
	if provider == SignInMicrosoft {
		cfg = MicrosoftOAuthConfig(clientID, clientSecret, p.redirectBase)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.configs[provider] = cfg
}

func (p *OAuthProviders) get(provider string) *oauth2.Config {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.configs[provider]
}
