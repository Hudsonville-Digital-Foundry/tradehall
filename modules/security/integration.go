package security

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	laravel "go.laravel.com"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/urls"

	"tradehall/core/integrations"
	"tradehall/core/settings"
)

const (
	tokenSetting   = "security.inbound"
	minTokenLength = 32
)

type storedToken struct {
	Token string `json:"token"`
}

// inboundToken is the token the Email Worker sends: SECURITY_INBOUND_TOKEN when set, otherwise the
// one Settings > Integrations saved. Empty turns the webhook off.
func inboundToken(ctx context.Context) string {
	if env := laravel.ServicesOf[*Security](ctx).token; env != "" {
		return env
	}
	token, err := savedToken(ctx)
	if err != nil {
		slog.WarnContext(ctx, "security: ignoring the saved inbound token", "error", err)
	}

	return token
}

func savedToken(ctx context.Context) (string, error) {
	saved, ok, err := settings.Get[storedToken](ctx, tokenSetting)
	if err != nil || !ok || saved.Token == "" {
		return "", err
	}
	token, err := crypt.DecryptString(ctx, saved.Token)
	if err != nil {
		return "", fmt.Errorf("the saved token no longer decrypts (was APP_KEY changed?): %w", err)
	}

	return token, nil
}

func (*Security) Integrations() []integrations.Integration {
	return []integrations.Integration{{
		Key:        "security",
		Name:       "Security reports",
		Summary:    "File email sent to your security address as private reports, through a Cloudflare Email Worker.",
		Icon:       "shield-alert",
		Permission: manageReports,
		EnvVar:     "SECURITY_INBOUND_TOKEN",
		Guide: []string{
			"Make up a long random token, such as with openssl rand -hex 32 or a password manager.",
			"Paste it here, then give the Email Worker the same token. The guide below has the Worker's code and settings.",
		},
		DocsURL: "https://github.com/Hudsonville-Digital-Foundry/tradehall/blob/main/docs/security-reports.md",
		Fields: []integrations.Field{
			{Key: "token", Label: "Token", Kind: integrations.Secret, Hint: fmt.Sprintf("At least %d characters.", minTokenLength)},
		},
		Status:     status,
		Connect:    connect,
		Test:       test,
		Disconnect: disconnect,
	}}
}

func status(ctx context.Context) (integrations.Status, error) {
	facts := []integrations.Fact{{Label: "Worker posts to", Value: urls.To(ctx, inboundPath)}}
	if laravel.ServicesOf[*Security](ctx).token != "" {
		return integrations.Status{Connected: true, FromEnv: true, Account: "SECURITY_INBOUND_TOKEN", Facts: facts}, nil
	}
	token, err := savedToken(ctx)
	if err != nil {
		return integrations.Status{}, err
	}
	if token == "" {
		return integrations.Status{}, nil
	}

	return integrations.Status{
		Connected: true, Account: "Token " + integrations.Hint(token), Saved: map[string]bool{"token": true}, Facts: facts,
	}, nil
}

func connect(ctx context.Context, values integrations.Values) (string, error) {
	if laravel.ServicesOf[*Security](ctx).token != "" {
		return "", integrations.ErrFromEnv
	}
	token := values.Get("token")
	if len(token) < minTokenLength {
		return "", integrations.Refuse("token", fmt.Sprintf("Use at least %d random characters.", minTokenLength))
	}
	sealed, err := crypt.EncryptString(ctx, token)
	if err != nil {
		return "", err
	}
	if err := settings.Put(ctx, tokenSetting, storedToken{Token: sealed}); err != nil {
		return "", err
	}

	return "Tradehall takes security reports. Give the Email Worker the same token.", nil
}

// test can't reach the Worker, so it says when mail last came through.
func test(ctx context.Context, _ string) (string, error) {
	if inboundToken(ctx) == "" {
		return "", errors.New("no token is set")
	}
	last, err := model.Query[Entry]().WhereEq("kind", kindEmail).OrderByDesc("id").First(ctx)
	if db.IsNotFound(err) {
		return "", errors.New("no email has arrived yet. Send one to your security address, then test again")
	}
	if err != nil {
		return "", err
	}

	return "The last email arrived " + last.CreatedAt.UTC().Format("January 2, 2006 at 15:04 UTC") + ".", nil
}

func disconnect(ctx context.Context) (string, error) {
	if laravel.ServicesOf[*Security](ctx).token != "" {
		return "", integrations.ErrFromEnv
	}
	if err := settings.Forget(ctx, tokenSetting); err != nil {
		return "", err
	}

	return "Tradehall no longer takes security reports. Point the address's routing rule back at your inbox in Cloudflare.", nil
}
