// Package demo turns an install into a public demo that anyone may sign in to: TRADEHALL_DEMO=true.
//
// A demo install starts over on a schedule (demo:reset drops every table, migrates, seeds the demo
// data again, and deletes uploads), refuses settings that hold secrets or reach other services,
// sends nothing out but its moderation requests, caps uploads and writes per visitor, and has
// Claude check every piece of text and every upload before it's saved. See docs/demo.md.
package demo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/schedule"

	"tradehall/core/files"
)

// Password is the seeded accounts' password, shown on the demo's login page.
const Password = "password"

// Login is a seeded account the login page offers.
type Login struct {
	Label string `json:"label"`
	Email string `json:"email"`
}

// Logins are the seeded accounts a visitor may try.
var Logins = []Login{
	{Label: "Owner", Email: "owner@tradehall.test"},
	{Label: "Technician", Email: "tech@tradehall.test"},
	{Label: "Client", Email: "client@tradehall.test"},
}

// Config is a demo install's settings, from the environment.
type Config struct {
	Enabled bool
	// ResetHours is how often the demo starts over, counted from midnight UTC.
	ResetHours int
	// ModerationKey is the Claude API key the moderator uses. ANTHROPIC_API_KEY stays unset in a
	// demo, so visitors can't run agents on the owner's account.
	ModerationKey   string
	ModerationModel string
	// ModerationOff turns the moderator off, for trying a demo locally.
	ModerationOff bool
	// ModerationDaily caps moderation requests a day across all visitors, which caps the bill.
	ModerationDaily int
	// WritesPerMinute and WritesPerHour cap each visitor's saves, counted by IP address.
	WritesPerMinute int
	WritesPerHour   int
	// UploadsPerHour caps each visitor's forms with files; UploadBytes caps each file and
	// UploadFiles the files kept until the next reset.
	UploadsPerHour int
	UploadBytes    int64
	UploadFiles    int
}

// Demo is the package that runs a demo install.
type Demo struct {
	config     Config
	migrations func() ([]db.Migration, error)
	moderator  *moderator
}

// New returns the demo package. migrations lists every migration the build ships, which a reset
// runs on the emptied database.
func New(migrations func() ([]db.Migration, error)) *Demo {
	return &Demo{migrations: migrations}
}

// active is read where no request or app is at hand: the HTTP client's hook and the upload check.
var active atomic.Bool

// Active reports whether this process runs a demo.
func Active() bool { return active.Load() }

func (d *Demo) Register(app *laravel.Registrar) error {
	env := app.Env()
	d.config = Config{
		Enabled:         env.Bool("TRADEHALL_DEMO", false),
		ResetHours:      env.Int("TRADEHALL_DEMO_RESET_HOURS", 1),
		ModerationKey:   env.String("TRADEHALL_DEMO_ANTHROPIC_KEY", ""),
		ModerationModel: env.String("TRADEHALL_DEMO_MODERATION_MODEL", "claude-haiku-5-5"),
		ModerationOff:   strings.EqualFold(env.String("TRADEHALL_DEMO_MODERATION", ""), "off"),
		ModerationDaily: env.Int("TRADEHALL_DEMO_MODERATION_DAILY", 1000),
		WritesPerMinute: env.Int("TRADEHALL_DEMO_WRITES_PER_MINUTE", 20),
		WritesPerHour:   env.Int("TRADEHALL_DEMO_WRITES_PER_HOUR", 200),
		UploadsPerHour:  env.Int("TRADEHALL_DEMO_UPLOADS_PER_HOUR", 10),
		UploadBytes:     int64(env.Int("TRADEHALL_DEMO_UPLOAD_KB", 2048)) << 10,
		UploadFiles:     env.Int("TRADEHALL_DEMO_UPLOAD_FILES", 200),
	}
	app.Services(d)

	active.Store(d.config.Enabled)
	files.CheckUpload = nil
	if !d.config.Enabled {
		return nil
	}

	if err := d.check(app); err != nil {
		return err
	}

	d.moderator = newModerator(d.config)
	files.CheckUpload = d.checkUpload

	app.Middleware(func(m *laravel.Middleware) {
		m.Global.Prepend(publicPaths{demo: d})
		m.Web.Prepend(limits{demo: d})
	})
	app.Commands(&resetCommand{demo: d})
	app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
		// No overlap lock: the lock lives in the cache table, which the reset drops.
		event := s.Command("demo:reset")
		if d.config.ResetHours == 1 {
			event.Hourly()
		} else {
			event.Cron(fmt.Sprintf("0 */%d * * *", d.config.ResetHours))
		}
	})

	return nil
}

// check refuses settings that would let a public demo spend the owner's money, reach real
// customers, or show a secret.
func (d *Demo) check(app *laravel.Registrar) error {
	env := app.Env()
	if d.config.ResetHours < 1 || d.config.ResetHours > 24 || 24%d.config.ResetHours != 0 {
		return fmt.Errorf("demo: TRADEHALL_DEMO_RESET_HOURS is %d; use a number of hours that divides a day, such as 1, 2, 3, 4, 6, 12, or 24", d.config.ResetHours)
	}
	if !d.config.ModerationOff && d.config.ModerationKey == "" {
		return errors.New("demo: set TRADEHALL_DEMO_ANTHROPIC_KEY for the moderator, or TRADEHALL_DEMO_MODERATION=off to run without one")
	}

	refused := map[string]string{
		"ANTHROPIC_API_KEY":      "visitors could run agents on it; the moderator uses TRADEHALL_DEMO_ANTHROPIC_KEY",
		"STRIPE_SECRET":          "visitors could reach Stripe",
		"STRIPE_WEBHOOK_SECRET":  "the demo takes no webhooks",
		"SENDGRID_API_KEY":       "the demo sends no email",
		"MAIL_SMTP_HOST":         "the demo sends no email",
		"SUPPORT_IMAP_HOST":      "the demo reads no mailbox",
		"SUPPORT_INBOUND_TOKEN":  "the demo takes no inbound email",
		"SECURITY_INBOUND_TOKEN": "the demo takes no inbound email",
		"TWILIO_ACCOUNT_SID":     "the demo sends no texts",
		"TRADEHALL_UPDATE_TOKEN": "a demo has no use for a GitHub token",
		"TRADEHALL_DEPLOY_HOOK":  "a demo doesn't update itself",
	}
	var problems []string
	for name, why := range refused {
		if env.String(name, "") != "" {
			problems = append(problems, fmt.Sprintf("%s must be empty (%s)", name, why))
		}
	}
	if mailer := strings.ToLower(env.String("MAIL_MAILER", "")); mailer != "" && mailer != "log" {
		problems = append(problems, "MAIL_MAILER must be log or empty, so the demo sends no email")
	}
	if len(problems) > 0 {
		return fmt.Errorf("demo: TRADEHALL_DEMO is on, but %s", strings.Join(problems, "; "))
	}

	return nil
}

// Settings returns the demo settings of the application ctx carries.
func Settings(ctx context.Context) Config {
	return laravel.ServicesOf[*Demo](ctx).config
}

// NextReset is when the demo next starts over.
func (c Config) NextReset(now time.Time) time.Time {
	now = now.UTC()
	next := now.Truncate(time.Hour).Add(time.Hour)
	for next.Hour()%c.ResetHours != 0 {
		next = next.Add(time.Hour)
	}

	return next
}

// Shared is what every page learns about the demo, or nil when this isn't one.
type Shared struct {
	NextResetAt time.Time `json:"next_reset_at"`
	ResetHours  int       `json:"reset_hours"`
	Logins      []Login   `json:"logins"`
	Password    string    `json:"password"`
}

// Share returns the demo's shared page props, nil outside a demo.
func Share(ctx context.Context, now time.Time) *Shared {
	config := Settings(ctx)
	if !config.Enabled {
		return nil
	}

	return &Shared{NextResetAt: config.NextReset(now), ResetHours: config.ResetHours, Logins: Logins, Password: Password}
}

// ErrOutbound is what a request to another service gets in a demo.
var ErrOutbound = errors.New("the demo doesn't connect to other services")

// HTTP stops the app's HTTP client from reaching anything but the moderator in a demo: Stripe,
// Cloudflare, webhooks, automation scripts' fetch, theme links, update checks, and the rest.
func HTTP(client *httpclient.Client) *httpclient.Client {
	return client.BeforeSending(func(req *http.Request) error {
		if Active() && req.URL.Host != moderationHost {
			return fmt.Errorf("%w (%s)", ErrOutbound, req.URL.Host)
		}

		return nil
	})
}
