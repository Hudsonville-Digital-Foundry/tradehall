// Package updates knows which version of Tradehall is running, and whether a newer release is out.
//
// The updates:check command reads the release list from GitHub at most once a day and stores what
// it found under the updates.status setting. The settings page and dashboard tell owners a release
// exists. Installs made by deploy/install.sh, and hosting platforms with a deploy hook, can then
// install it with one click or automatically (updater.go); others show the steps to update.
package updates

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/schedule"

	"golang.org/x/mod/semver"

	"tradehall/core/settings"
)

// Version is this build's release. The release workflow tags vX.Y.Z to match it.
const Version = "0.12.1"

const (
	statusKey  = "updates.status"
	checkEvery = 24 * time.Hour
	notesLimit = 20_000
)

// The image workflows set these with -ldflags "-X tradehall/updates.commit=... -X tradehall/updates.build=...".
var (
	commit = ""
	build  = ""
)

type Config struct {
	// Check is false to stop asking GitHub for new releases. TRADEHALL_UPDATE_CHECK sets it.
	Check bool
	// Repository is TRADEHALL_UPDATE_REPOSITORY.
	Repository string
	// Channel is stable, or prerelease to hear about release candidates too.
	Channel string
	// Token is a GitHub token, needed only while the repository is private.
	Token string
	// Install is compose, kubernetes, hosted (a platform such as Render or Fly.io), or other.
	// Left empty, Tradehall works it out.
	Install string
	// UpdaterDir is the folder shared with the host's updater (TRADEHALL_UPDATER_DIR), which
	// deploy/compose.yml mounts. See updater.go.
	UpdaterDir string
	// DeployHook is a hosting platform's deploy hook URL (TRADEHALL_DEPLOY_HOOK), called with
	// DeployHookMethod and DeployHookToken as a bearer token when it needs one.
	DeployHook       string
	DeployHookMethod string
	DeployHookToken  string
}

// Updates is the package that schedules release checks and holds their settings.
type Updates struct {
	config     Config
	migrations func() ([]db.Migration, error)
}

// New takes the application's full migration list, which migrate:wait compares with the database.
func New(migrations func() ([]db.Migration, error)) *Updates {
	return &Updates{migrations: migrations}
}

func (u *Updates) Register(app *laravel.Registrar) error {
	env := app.Env()
	u.config = Config{
		Check:      env.Bool("TRADEHALL_UPDATE_CHECK", true),
		Repository: env.String("TRADEHALL_UPDATE_REPOSITORY", "hudsonville-digital-foundry/tradehall"),
		Channel:    env.String("TRADEHALL_UPDATE_CHANNEL", "stable"),
		Token:      env.String("TRADEHALL_UPDATE_TOKEN", ""),
		Install:    env.String("TRADEHALL_INSTALL", ""),
		UpdaterDir: env.String("TRADEHALL_UPDATER_DIR", ""),

		DeployHook:       env.String("TRADEHALL_DEPLOY_HOOK", ""),
		DeployHookMethod: strings.ToUpper(env.String("TRADEHALL_DEPLOY_HOOK_METHOD", "POST")),
		DeployHookToken:  env.String("TRADEHALL_DEPLOY_HOOK_TOKEN", ""),
	}

	app.Services(u)
	app.Commands(&checkCommand{}, &migrateSafely{updates: u}, &migrateWait{updates: u})
	app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
		s.Command("updates:check").Hourly().WithoutOverlapping()
	})

	return nil
}

// Settings returns the update settings of the application ctx carries.
func Settings(ctx context.Context) Config {
	return laravel.ServicesOf[*Updates](ctx).config
}

// Running is the build that is running.
type Running struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	// Build is release for a tagged release image, edge for an image built from main, and custom
	// for anything else, such as an image with extra modules compiled in.
	Build string `json:"build"`
}

func Current() Running {
	running := Running{Version: Version, Commit: commit, Build: "custom"}
	if build == "release" || build == "edge" {
		running.Build = build
	}

	if running.Commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, setting := range info.Settings {
				if setting.Key == "vcs.revision" {
					running.Commit = setting.Value
				}
			}
		}
	}
	running.Commit = running.Commit[:min(len(running.Commit), 12)]

	return running
}

// Status is what the last check found.
type Status struct {
	CheckedAt *time.Time `json:"checked_at"`
	Latest    *Release   `json:"latest"`
	Error     *string    `json:"error"`
}

type Release struct {
	Version     string  `json:"version"`
	Name        string  `json:"name"`
	URL         string  `json:"url"`
	PublishedAt *string `json:"published_at"`
	Prerelease  bool    `json:"prerelease"`
	Notes       string  `json:"notes"`
}

// IsNewer reports whether this release is newer than the running build.
func (r Release) IsNewer() bool {
	return Newer(r.Version, Version)
}

// Newer reports whether version a is newer than b. Versions that don't parse compare as equal.
func Newer(a, b string) bool {
	a, b = "v"+a, "v"+b
	if !semver.IsValid(a) || !semver.IsValid(b) {
		return false
	}

	return semver.Compare(a, b) > 0
}

func CurrentStatus(ctx context.Context) (Status, error) {
	status, _, err := settings.Get[Status](ctx, statusKey)

	return status, err
}

// Available returns the newer release owners should hear about, or nil.
func Available(ctx context.Context) (*Release, error) {
	if !Settings(ctx).Check {
		return nil, nil
	}

	status, err := CurrentStatus(ctx)
	if err != nil || status.Latest == nil || !status.Latest.IsNewer() {
		return nil, err
	}

	return status.Latest, nil
}

// Check asks GitHub for the newest release on the configured channel and stores the answer. A
// failed request is stored too, so the settings page can say why it has no answer.
func Check(ctx context.Context) (Status, error) {
	status, err := CurrentStatus(ctx)
	if err != nil {
		return status, err
	}

	now := date.Now(ctx)
	status.CheckedAt = &now

	latest, err := newestRelease(ctx)
	if err != nil {
		slog.WarnContext(ctx, "update check failed", "error", err)
		message := err.Error()
		status.Error = &message
	} else {
		status.Latest = latest
		status.Error = nil
	}

	return status, settings.Put(ctx, statusKey, status)
}

type githubRelease struct {
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	HTMLURL     string  `json:"html_url"`
	PublishedAt *string `json:"published_at"`
	Draft       bool    `json:"draft"`
	Prerelease  bool    `json:"prerelease"`
	Body        string  `json:"body"`
}

func newestRelease(ctx context.Context) (*Release, error) {
	config := Settings(ctx)
	client := httpclient.Header("Accept", "application/vnd.github+json").
		UserAgent("tradehall/" + Version)
	if config.Token != "" {
		client = client.Token(config.Token)
	}

	response, err := client.Get(ctx, fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=30", config.Repository))
	if err != nil {
		return nil, err
	}
	if response.Status != 200 {
		return nil, fmt.Errorf("GitHub answered with status %d.", response.Status)
	}

	releases, err := response.JSON[[]githubRelease]()
	if err != nil {
		return nil, errors.New("GitHub sent a release list Tradehall couldn't read.")
	}

	var newest *Release
	for _, candidate := range releases {
		release, ok := releaseFrom(candidate)
		if !ok || (release.Prerelease && config.Channel != "prerelease") {
			continue
		}
		if newest == nil || Newer(release.Version, newest.Version) {
			newest = &release
		}
	}

	return newest, nil
}

func releaseFrom(release githubRelease) (Release, bool) {
	version := strings.TrimPrefix(release.TagName, "v")
	if release.Draft || !semver.IsValid("v"+version) {
		return Release{}, false
	}

	name := release.Name
	if name == "" {
		name = release.TagName
	}

	return Release{
		Version:     version,
		Name:        name,
		URL:         release.HTMLURL,
		PublishedAt: release.PublishedAt,
		Prerelease:  release.Prerelease || semver.Prerelease("v"+version) != "",
		Notes:       string([]rune(release.Body)[:min(len([]rune(release.Body)), notesLimit)]),
	}, true
}

// Install says how this copy of Tradehall was installed, which decides the update steps owners see.
func Install(ctx context.Context) string {
	switch Settings(ctx).Install {
	case "compose", "docker":
		return "compose"
	case "kubernetes":
		return "kubernetes"
	case "hosted":
		return "hosted"
	case "other":
		return "other"
	}

	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return "kubernetes"
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return "compose"
	}

	return "other"
}

// checkCommand checks for a new release when the last check is a day old. The scheduler runs it
// hourly, so a new install hears about releases within the hour instead of the next day.
type checkCommand struct {
	force bool
}

func (*checkCommand) Name() string        { return "updates:check" }
func (*checkCommand) Description() string { return "Check for a new Tradehall release" }

func (c *checkCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.force, "force", false, "Check even if the last check was less than a day ago")
}

func (c *checkCommand) Run(ctx context.Context, out *console.Console) error {
	if err := c.check(ctx, out); err != nil {
		return err
	}

	version, err := AutoUpdateIfDue(ctx)
	if version != "" {
		if err != nil {
			out.Warn(fmt.Sprintf("Couldn't start the automatic update to %s: %s", version, err))
			return nil
		}
		out.Info(fmt.Sprintf("Started the automatic update to Tradehall %s.", version))
	}

	return err
}

func (c *checkCommand) check(ctx context.Context, out *console.Console) error {
	if !Settings(ctx).Check {
		out.Info("Update checks are turned off (TRADEHALL_UPDATE_CHECK=false).")
		return nil
	}

	if !c.force {
		status, err := CurrentStatus(ctx)
		if err != nil {
			return err
		}
		if status.CheckedAt != nil && status.CheckedAt.Add(checkEvery).After(date.Now(ctx)) {
			out.Info("Checked for updates within the last day.")
			return nil
		}
	}

	status, err := Check(ctx)
	if err != nil {
		return err
	}

	switch {
	case status.Error != nil:
		out.Warn("Couldn't check for updates: " + *status.Error)
	case status.Latest != nil && status.Latest.IsNewer():
		out.Info(fmt.Sprintf("Tradehall %s is available.", status.Latest.Version))
	default:
		out.Info("Tradehall is up to date.")
	}

	return nil
}
