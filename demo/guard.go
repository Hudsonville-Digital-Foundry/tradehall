package demo

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	laravel "go.laravel.com"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"tradehall/core/models"
)

// Reasons a demo gives for what it switches off.
const (
	accountsOff = "Sign-in details are shared by every demo visitor, so they can't be changed here."
	servicesOff = "This connects to other services or holds secrets, so it's off in the demo."
	agentsOff   = "AI agents are off in the demo."
	paymentsOff = "Online payments are off in the demo."
	codeOff     = "Custom code and logos are off in the demo."
)

// switchedOff are the saves a demo refuses, by path pattern.
var switchedOff = []struct {
	patterns []string
	reason   string
}{
	{[]string{
		"settings/profile", "settings/password", "settings/two-factor", "settings/two-factor/*",
		"settings/users", "settings/users/*", "settings/roles/*/two-factor",
		"forgot-password", "reset-password", "invitations", "setup",
	}, accountsOff},
	{[]string{
		"settings/email", "settings/email/*", "settings/storage", "settings/storage/*",
		"settings/backups", "settings/backups/*", "settings/updates/*",
		"settings/connections", "settings/connections/*",
		"settings/integrations/*", "settings/integrations/*/test",
		"settings/automation-secrets", "settings/automation-secrets/*",
		"settings/domains", "settings/domains/*", "domain-syncs",
		"settings/branding/theme/import",
	}, servicesOff},
	{[]string{"agents", "agents/*", "automation-drafts", "automation-drafts/*"}, agentsOff},
	{[]string{"portal/billing/*", "portal/invoices/*/pay"}, paymentsOff},
	{[]string{"settings/branding/code", "settings/branding/logo", "settings/branding/logo-dark", "settings/branding/favicon"}, codeOff},
}

// closedPaths answer nothing in a demo: machine clients and webhooks, which skip the moderator.
var closedPaths = []string{"/mcp", "/oauth/", "/.well-known/oauth", "/intake/", "/stripe/webhook", "/support/inbound-email", "/security/inbound-email"}

// publicPaths runs on every request: it closes the paths above, keeps search engines out, and
// answers while a reset runs.
type publicPaths struct{ demo *Demo }

func (p publicPaths) Handle(r *web.Request, next web.Next) *web.Response {
	if resetting() && r.URL.Path != "/up" {
		return web.HTML(resettingPage).WithStatus(http.StatusServiceUnavailable).WithHeader("Retry-After", "15")
	}
	for _, closed := range closedPaths {
		if r.URL.Path == closed || strings.HasPrefix(r.URL.Path, closed) {
			return web.Text("Not available in the demo.").WithStatus(http.StatusNotFound)
		}
	}

	return next(r).WithHeader("X-Robots-Tag", "noindex, nofollow")
}

const resettingPage = `<!doctype html><meta charset="utf-8"><meta http-equiv="refresh" content="15"><title>Resetting the demo</title>
<body style="font-family:system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0">
<p>The demo is starting over with fresh data. This page reloads in a few seconds.</p></body>`

// limits tightens each route's body limits before the body is read.
type limits struct{ demo *Demo }

func (l limits) Handle(r *web.Request, next web.Next) *web.Response {
	current := r.Limits()
	r.SetLimits(web.Limits{
		Body:    tighter(current.Body, 256<<10),
		Uploads: tighter(current.Uploads, 3*l.demo.config.UploadBytes+64<<10),
		Fields:  current.Fields,
		Files:   int(tighter(int64(current.Files), 3)),
	})

	return next(r)
}

func tighter(limit, cap int64) int64 {
	if limit < 0 || limit > cap {
		return cap
	}

	return limit
}

// Guard checks each save in a demo: it refuses what the demo switches off, holds each visitor to
// their share of saves and uploads, and has the moderator read the text. It reads the signed-in
// user, so it goes in the web group after auth.Session; outside a demo it does nothing.
type Guard struct{}

func (Guard) Handle(r *web.Request, next web.Next) *web.Response {
	d := laravel.ServicesOf[*Demo](r)
	if !d.config.Enabled {
		return next(r)
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		if r.Is("settings/backups/*") {
			return web.Abort(http.StatusNotFound)
		}
		return next(r)
	}

	for _, off := range switchedOff {
		if r.Is(off.patterns...) {
			return refuse(r, "", off.reason)
		}
	}

	config := d.config
	if _, err := rate.Attempt(r, "demo:writes:"+r.IP(), rate.PerMinute(config.WritesPerMinute), rate.PerHour(config.WritesPerHour)); err != nil {
		return refuseLimited(r, err, "You're saving faster than the demo allows. Try again in %s.")
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if config.uploadsOff() {
			return refuse(r, "", uploadsOff)
		}
		if _, err := rate.Attempt(r, "demo:uploads:"+r.IP(), rate.PerHour(config.UploadsPerHour)); err != nil {
			return refuseLimited(r, err, "You've uploaded as much as the demo allows for now. Try again in %s.")
		}
	}

	// Visitors who aren't signed in can only sign in, which saves nothing anyone else sees.
	if models.CurrentUser(r) == nil {
		return next(r)
	}

	var fields []field
	r.Transform(func(key string, value any) any {
		if text, ok := value.(string); ok && worthReading(key, text) {
			fields = append(fields, field{Key: key, Text: text})
		}

		return value
	})
	if err := r.ParseInput(); err != nil {
		return web.Fail(err)
	}

	verdict, err := d.moderator.Text(r, fields)
	if err != nil {
		if errors.Is(err, ErrModerationLimit) || errors.Is(err, ErrModerationUnavailable) {
			r.Report(err)
			return refuse(r, "", sentence(err))
		}
		return web.Fail(err)
	}
	if !verdict.Allowed {
		return refuse(r, verdict.Field, verdict.Reason)
	}

	return next(r)
}

// refuse sends the visitor back with the reason as a toast, and on the field when there is one.
func refuse(r *web.Request, key, reason string) *web.Response {
	errs := validation.Errors{{Field: "demo", Messages: []string{reason}}}
	if key != "" && key != "demo" && key != "file" {
		errs = append(errs, validation.FieldError{Field: key, Messages: []string{reason}})
	}

	return web.Fail(&web.InputError{Fields: errs})
}

func refuseLimited(r *web.Request, err error, message string) *web.Response {
	tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
	if !ok {
		return web.Fail(err)
	}
	wait := time.Duration(math.Ceil(tooMany.RetryAfter.Seconds())) * time.Second
	return refuse(r, "", fmt.Sprintf(message, wait))
}

// skippedKeys are inputs the moderator doesn't read: secrets, codes, and signatures drawn as images.
var skippedKeys = []string{"password", "token", "secret", "signature", "recovery", "_method"}

var (
	colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
	datePattern  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}([T ][\d:.]+(Z|[+-]\d{2}:?\d{2})?)?$`)
)

// worthReading reports whether text is something a person wrote, rather than a number, date,
// color, secret, or encoded file.
func worthReading(key, text string) bool {
	last := strings.ToLower(key[strings.LastIndex(key, ".")+1:])
	if last == "code" {
		return false
	}
	for _, skipped := range skippedKeys {
		if strings.Contains(last, skipped) {
			return false
		}
	}
	if strings.HasPrefix(text, "data:") || colorPattern.MatchString(text) || datePattern.MatchString(text) {
		return false
	}

	return strings.IndexFunc(text, unicode.IsLetter) >= 0
}

func sentence(err error) string {
	message := err.Error()
	if i := strings.Index(message, ": "); i > 0 && errors.Is(err, ErrModerationUnavailable) {
		message = ErrModerationUnavailable.Error()
	}

	return strings.ToUpper(message[:1]) + message[1:] + "."
}

// resettingMarker exists while demo:reset runs. It lives in the storage volume, which the server,
// worker, and scheduler share.
const resettingMarker = "storage/app/.demo-resetting"

// resetting reports whether a reset is running. A marker older than ten minutes is from a reset
// that died, and is ignored.
func resetting() bool {
	info, err := os.Stat(resettingMarker)

	return err == nil && time.Since(info.ModTime()) < 10*time.Minute
}
