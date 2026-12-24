package bootstrap

import (
	"context"
	"html/template"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"tradehall/commands"
	"tradehall/core"
	"tradehall/core/branding"
	"tradehall/core/files"
	"tradehall/core/impersonation"
	"tradehall/core/mailers"
	"tradehall/core/models"
	"tradehall/core/sso"
	"tradehall/core/twofactor"
	"tradehall/database/migrations"
	"tradehall/database/schema"
	"tradehall/database/seeders"
	"tradehall/demo"
	"tradehall/resources"
	"tradehall/routes"
	"tradehall/updates"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			files.Configure(cfg, env)
			mailers.Configure(cfg, env)
		},
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Global.Append(web.MiddlewareFunc(secureHeaders))
			m.Global.Append(web.MiddlewareFunc(cacheGrants))
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(web.MiddlewareFunc(shareRootBranding))
			m.Web.Append(web.MiddlewareFunc(brandHead))
			m.Web.Append(twofactor.Enforce{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
			// After Inertia, so their refusals redirect the way Inertia forms expect.
			m.Web.Append(impersonation.Guard{})
			m.Web.Append(demo.Guard{})
			m.Web.Append(core.AuditRequests{})
		},
		LogHandler: startErrorTracking,
		Errors:     web.Errors{Report: reportError, Render: renderError},
		Head: head.Config{
			Errors: func(int) head.Head { return head.Head{Robots: "noindex, nofollow"} },
		},

		Views: resources.Views,
		ViewFuncs: func(ctx context.Context) template.FuncMap {
			return template.FuncMap{
				"brand":         func() (branding.Mail, error) { return branding.CurrentMail(ctx) },
				"errorTracking": func() browserErrorTracking { return browserErrors },
			}
		},

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		HTTP: demo.HTTP,

		Commands: commands.All,
		Schedule: commands.Schedule,
		Packages: append([]laravel.Package{trustedProxies{}, updates.New(allMigrations), demo.New(allMigrations), files.New(), mailers.New(), sso.New()}, modules()...),
	}
}

// trustedProxies trusts the X-Forwarded-* headers of the proxies TRUSTED_PROXIES lists, as
// comma-separated addresses or networks such as 10.0.0.0/8. Behind a TLS-terminating proxy,
// generated URLs (OAuth metadata, Stripe redirects) need the forwarded scheme and host.
type trustedProxies struct{}

func (trustedProxies) Register(app *laravel.Registrar) error {
	branding.UseSafeModeFrom(app.Env().String("TRADEHALL_SAFE_MODE", ""))

	var proxies []string
	for _, proxy := range strings.Split(app.Env().String("TRUSTED_PROXIES", ""), ",") {
		if proxy = strings.TrimSpace(proxy); proxy != "" {
			proxies = append(proxies, proxy)
		}
	}

	if len(proxies) > 0 {
		app.Middleware(func(m *laravel.Middleware) {
			m.Proxies = proxies
		})
	}

	return nil
}

// allMigrations is every migration the build ships, the app's and its packages', for migrate:wait.
func allMigrations() ([]db.Migration, error) {
	return laravel.Migrations(Options())
}

// cacheGrants reads each person's grants once per request, however many permissions it checks.
func cacheGrants(r *web.Request, next web.Next) *web.Response {
	return next(r.WithContext(models.CacheGrants(r)))
}
