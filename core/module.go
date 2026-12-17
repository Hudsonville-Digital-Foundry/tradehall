// Package core is Tradehall's kernel: the module contract, the registry of installed modules,
// and core's own permissions, settings pages, tools, and dashboard widgets.
//
// The entities every module shares live in core/models, and the helpers modules call live beside
// it: access for permission checks, billing for billing intake, activity for the client timeline,
// settings and branding for runtime settings, tools, signals, and dashboard.
package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"

	"tradehall/core/access"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/fields"
	"tradehall/core/integrations"
	"tradehall/core/models"
	"tradehall/core/notify"
	"tradehall/core/runs"
	"tradehall/core/search"
	"tradehall/core/signals"
	"tradehall/core/tools"
)

// Module is a Laravel package that also tells Tradehall how to present it. Register (from
// laravel.Package) adds what the module runs: routes, migrations, commands, listeners, and
// services. The other methods describe it to Tradehall. Embed Defaults to leave out any of them.
type Module interface {
	laravel.Package

	Manifest() Manifest
	// Permissions are the keys the module checks, so accounts can grant them to roles.
	Permissions() []Permission
	// PortalPermissions are what a client contact may see and do in the portal, area by area, such
	// as seeing invoices. Every contact holds them for their own client until an owner narrows one
	// under Settings > Portal access, such as to billing contacts.
	PortalPermissions() []Permission
	// Resources are the kinds of record the module's permissions guard, with the attributes a
	// grant's conditions may test. See docs/modules.md, Grants and conditions.
	Resources() []access.Resource
	// Navigation is the module's entries in the staff sidebar, each under a NavGroup.
	Navigation() []NavItem
	// PortalNavigation is the module's entries in the client portal's sidebar, which has no groups.
	PortalNavigation() []NavItem
	// PortalTasks lists what the signed-in contact has to do, such as invoices to pay or contracts
	// to sign, for the "Waiting on you" panel on their portal home.
	PortalTasks(ctx context.Context, user *models.User) ([]PortalTask, error)
	// ClientTabs are tabs on a client's page. {client} in a tab's path becomes the client's ID.
	ClientTabs() []ClientTab
	// InvoiceActions are buttons on an unpaid invoice in the client portal, such as a payment
	// provider's "Pay now". {invoice} in a path becomes the invoice's ID. The button posts there.
	InvoiceActions() []InvoiceAction
	// Tools are actions agents and MCP clients can take.
	Tools() []tools.Tool
	// Signals are moments the module announces, which agents can be set to act on.
	Signals() []signals.Kind
	// Notifications are the phone and browser notifications the module sends with notify.Send,
	// beyond its signals, which notify on their own.
	Notifications() []notify.Kind
	// Events are the catalog events the module publishes, which automations can run on.
	Events() []catalog.Kind
	// Dashboard is the module's stats and lists for the staff dashboard.
	Dashboard() []dashboard.Source
	// Settings are pages under Settings: the user's own preferences under Account, and controls
	// for the whole business under Business. Each page renders with @/layouts/SettingsLayout.
	Settings() []SettingsSection
	// Runs are the module's background runs, for the monitoring page.
	Runs() []runs.Source
	// Search finds the module's records for the staff command palette.
	Search() []search.Source
	// CustomFields are the module's record types the owner can add custom fields to.
	CustomFields() []fields.Entity
	// QuickActions are things staff can start from the command palette or a keyboard shortcut,
	// such as writing a new invoice.
	QuickActions() []QuickAction
	// Tour is the module's stops on the welcome tour new staff get on their first sign-in, one for
	// each of its sidebar pages. A stop shows only to people who have its page in their sidebar.
	Tour() []TourStep
	// PortalTour is the module's stops on the client portal's welcome tour.
	PortalTour() []TourStep
	// Integrations are the module's cards on Settings > Integrations, for outside services it
	// connects to, such as Stripe.
	Integrations() []integrations.Integration
	// EncryptedColumns are the module's columns that hold values encrypted with APP_KEY, so
	// secrets:reencrypt can move them to a new key. Encrypted values in core/settings are found on
	// their own.
	EncryptedColumns() []EncryptedColumn
}

// Defaults gives a module every optional method, returning nothing.
type Defaults struct{}

func (Defaults) Permissions() []Permission       { return nil }
func (Defaults) PortalPermissions() []Permission { return nil }
func (Defaults) Resources() []access.Resource    { return nil }
func (Defaults) Navigation() []NavItem           { return nil }
func (Defaults) PortalNavigation() []NavItem     { return nil }
func (Defaults) PortalTasks(context.Context, *models.User) ([]PortalTask, error) {
	return nil, nil
}
func (Defaults) ClientTabs() []ClientTab         { return nil }
func (Defaults) InvoiceActions() []InvoiceAction { return nil }
func (Defaults) Tools() []tools.Tool             { return nil }
func (Defaults) Signals() []signals.Kind         { return nil }
func (Defaults) Notifications() []notify.Kind    { return nil }
func (Defaults) Events() []catalog.Kind          { return nil }
func (Defaults) Dashboard() []dashboard.Source   { return nil }
func (Defaults) Settings() []SettingsSection     { return nil }
func (Defaults) Runs() []runs.Source             { return nil }
func (Defaults) Search() []search.Source         { return nil }
func (Defaults) CustomFields() []fields.Entity   { return nil }
func (Defaults) QuickActions() []QuickAction     { return nil }
func (Defaults) Tour() []TourStep                { return nil }
func (Defaults) PortalTour() []TourStep          { return nil }

func (Defaults) Integrations() []integrations.Integration { return nil }
func (Defaults) EncryptedColumns() []EncryptedColumn      { return nil }

// EncryptedColumn is a column whose values are encrypted with APP_KEY, as crypt.Encrypted fields
// and crypt.EncryptString write them.
type EncryptedColumn struct {
	Table  string
	Column string
}

// PortalActivity is a module whose entries on a client's portal home follow another module's portal
// permission, such as a payment provider's payments following who may see invoices. Without it, a
// module's entries show to contacts who hold any of its portal permissions, or to every contact
// when it declares none.
type PortalActivity interface {
	PortalActivityPermission() string
}

type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

type Permission struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Resource is the Type of the access.Resource the permission guards, when its grants can carry
	// conditions on records.
	Resource string `json:"resource,omitempty"`
}

type PermissionGroup struct {
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

// QuickAction opens a page that starts something, such as a new invoice, from the command palette
// or a keyboard shortcut.
type QuickAction struct {
	// Key names the action for keyboard shortcuts, such as "invoices.create". Keep it stable, since
	// users' custom shortcuts are saved against it.
	Key   string `json:"key"`
	Label string `json:"label"`
	Href  string `json:"href"`
	// Icon names one of the icons in resources/js/lib/icons.ts.
	Icon       string `json:"icon"`
	Permission string `json:"-"`
}

type NavItem struct {
	Label string `json:"label"`
	Href  string `json:"href"`
	// Group is the sidebar heading the entry sits under. Leave it empty in PortalNavigation.
	Group NavGroup `json:"group"`
	// Icon names one of the icons in resources/js/lib/icons.ts, such as "life-buoy".
	Icon string `json:"icon"`
	// Order sorts entries within their group, lower first. Core's entries use multiples of 10.
	Order      int    `json:"-"`
	Permission string `json:"-"`
	// Badge is a count shown beside the label, such as unread messages. Check sets it.
	Badge int `json:"badge,omitzero"`
	// Check, when set, runs on each page for a user who holds Permission: it can hide the entry,
	// such as for a feature the owner turned off, and returns its badge. Keep it quick.
	Check func(ctx context.Context, user *models.User) (show bool, badge int, err error) `json:"-"`
	// Tabs, when set, counts what's worth a look by where it sits on the entry's pages, keyed by
	// link, such as {"/backoffice/bank?show=review": 3}. The badge is their sum, and the tabs that
	// lead to each link show its count, so the two never drift apart. A key's query names the list
	// tab (or filter) holding the records; a page tab with no query matches every key on its path.
	// It runs after Check, which can still hide the entry, and replaces Check's badge.
	Tabs func(ctx context.Context, user *models.User) (map[string]int, error) `json:"-"`
	// TabBadges is what Tabs counted, for the pages' tabs. Keys with nothing to count are left out.
	TabBadges map[string]int `json:"tab_badges,omitempty"`
}

// NavGroup is a heading in the staff sidebar. Use one of core's, or name a new one, which shows
// after Automation and before Admin.
type NavGroup string

const (
	NavWork NavGroup = "Work"
	// NavServices holds what you look after for clients, such as their websites and accounts.
	NavServices   NavGroup = "Services"
	NavSales      NavGroup = "Sales"
	NavAutomation NavGroup = "Automation"
	NavAdmin      NavGroup = "Admin"
)

func (g NavGroup) rank() int {
	switch g {
	case "":
		return 0
	case NavWork:
		return 10
	case NavServices:
		return 15
	case NavSales:
		return 20
	case NavAutomation:
		return 30
	case NavAdmin:
		return 90
	default:
		return 50
	}
}

type ClientTab struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	// Group puts the tab under one of the client page's headings. Without one, the tab stands on
	// its own after the groups.
	Group ClientTabGroup `json:"-"`
	// Order sorts the tabs within their group, lower first.
	Order      int    `json:"-"`
	Permission string `json:"-"`
	// Summary, when set, sums up the tab's records for one client, as the person may see them: its
	// count goes on the tab and its line on the client's Overview. Keep it to a quick query or two.
	Summary func(ctx context.Context, user *models.User, clientID int64) (TabSummary, error) `json:"-"`
	// Optional tabs with a Summary hide while the client has nothing there, behind Show all, such
	// as Google Workspace for a client on Microsoft 365.
	Optional bool `json:"-"`
}

// TabSummary is what a client tab holds for one client.
type TabSummary struct {
	// Count is every record, so an empty optional tab can hide.
	Count int `json:"count"`
	// Badge is the number worth a look, such as open tickets, shown beside the tab's name.
	Badge int `json:"badge,omitempty"`
	// Detail is one short line for the client's Overview, such as "2 open, 1 waiting on the client".
	Detail string `json:"detail,omitempty"`
	// Attention marks something to act on, such as an overdue invoice or a site that's down.
	Attention bool `json:"attention,omitempty"`
}

// ClientTabGroup is a heading on a client's page. A group with more than one tab shows its tabs
// in a row under the headings, so the page stays one row wide however many modules are installed.
type ClientTabGroup string

const (
	ClientSupport  ClientTabGroup = "Support"
	ClientWork     ClientTabGroup = "Work"
	ClientServices ClientTabGroup = "Services"
	ClientBilling  ClientTabGroup = "Billing"
)

func (g ClientTabGroup) rank() int {
	switch g {
	case ClientSupport:
		return 10
	case ClientWork:
		return 20
	case ClientServices:
		return 30
	case ClientBilling:
		return 40
	default:
		return 50
	}
}

// Link is a tab or action with its path filled in.
type Link struct {
	Label string `json:"label"`
	Href  string `json:"href"`
	// Group is a client tab's heading.
	Group string `json:"group,omitempty"`
	// Summary and Optional come from a client tab's Summary.
	Summary  *TabSummary `json:"summary,omitempty"`
	Optional bool        `json:"optional,omitempty"`
}

type InvoiceAction struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	// Show, when set, hides the button when it returns false, such as for a provider that isn't
	// connected.
	Show func(ctx context.Context) bool `json:"-"`
}

// SettingsGroup is the heading a settings page sits under in the settings menu.
type SettingsGroup string

const (
	// Account holds the signed-in person's own preferences.
	Account SettingsGroup = "account"
	// Team holds staff logins, roles, and who can reach what.
	Team SettingsGroup = "team"
	// Workspace holds how the business looks and what its records hold.
	Workspace SettingsGroup = "workspace"
	// Services holds how each module's work runs: invoicing, plans, booking, checkups, domains.
	Services SettingsGroup = "services"
	// Connections holds outside services, email, and the secrets automations use.
	Connections SettingsGroup = "connections"
	// System holds storage, backups, monitoring, and updates.
	System SettingsGroup = "system"

	// Business is the group every business-wide page sat in before settings were split up.
	//
	// Deprecated: pick the group that fits; Business lands in Services.
	Business = Services
)

var settingsGroupOrder = []SettingsGroup{Account, Team, Workspace, Services, Connections, System}

// rank orders groups in the menu. A group a module names itself sits before System.
func (g SettingsGroup) rank() int {
	if i := slices.Index(settingsGroupOrder, g); i >= 0 {
		return i * 10
	}

	return slices.Index(settingsGroupOrder, System)*10 - 5
}

type SettingsSection struct {
	Label       string        `json:"label"`
	Href        string        `json:"href"`
	Description string        `json:"description"`
	Group       SettingsGroup `json:"group"`
	// Parent is the Href of the page this one is a tab of, such as Theme under Branding. A tab
	// stays out of the menu and shows as a tab across the top of its parent and its siblings.
	Parent string `json:"parent,omitempty"`
	// Tab is the page's label on its tabs when it differs from the menu's, such as "Password" for
	// the page the menu calls "Sign-in and security".
	Tab string `json:"tab,omitempty"`
	// Keywords are other words people search for to find the page, such as the services an
	// integrations page connects.
	Keywords []string `json:"keywords,omitempty"`
	// Permission is who may open the page. Business sections need one; account sections without
	// one show to everyone, client contacts included.
	Permission string `json:"-"`
	// StaffOnly keeps an account section only staff use, such as AI connections, from client
	// contacts.
	StaffOnly bool `json:"-"`
}

// Matches says whether the page's label, description, or keywords contain every word of query.
func (s SettingsSection) Matches(query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return false
	}
	text := strings.ToLower(strings.Join(append([]string{s.Label, s.Description}, s.Keywords...), " "))
	for _, word := range words {
		if !strings.Contains(text, word) {
			return false
		}
	}

	return true
}

// Texter is a module that can text a phone number, such as support through Twilio. Core texts
// sign-in codes through it.
type Texter interface {
	// CanText says whether texting is set up, so a page can offer it.
	CanText(ctx context.Context) (bool, error)
	// TextNow sends one text and returns once the provider took it. It returns an error wrapping
	// ErrCantText when texting isn't set up or the number replied STOP.
	TextNow(ctx context.Context, to, body string) error
}

// ErrCantText is why a Texter didn't send: texting isn't set up, or the number opted out.
var ErrCantText = errors.New("can't text this number")

// ErrOptedOut is ErrCantText for a number that replied STOP.
var ErrOptedOut = fmt.Errorf("%w: it replied STOP", ErrCantText)

// Assistant is a module that can ask Claude for a quick answer in a fixed shape, such as agents.
// Support's phone attendant asks it what to say next while a caller waits, so it answers in one
// model turn, without tools.
type Assistant interface {
	// CanAsk says whether Claude is connected, so a page can say what's missing.
	CanAsk(ctx context.Context) bool
	// Ask sends the conversation and returns Claude's answer as JSON matching the question's
	// schema. It returns an error wrapping ErrNoAssistant when Claude isn't connected.
	Ask(ctx context.Context, q Question) ([]byte, error)
}

// Question is one request to an Assistant.
type Question struct {
	System string
	Turns  []QuestionTurn
	// Schema is the JSON schema the answer follows. Every object in it needs
	// "additionalProperties": false and every property listed as required.
	Schema map[string]any
	// Purpose names what the question is for, such as "Phone attendant", on the usage report.
	Purpose string
	// Model and Effort are left empty for the assistant's defaults.
	Model  string
	Effort string
	// Timeout caps the request, since a caller is waiting. Zero means 30 seconds.
	Timeout time.Duration
}

// QuestionTurn is one message in a Question: Role is "user" or "assistant".
type QuestionTurn struct {
	Role string
	Text string
}

// ErrNoAssistant is why an Assistant didn't answer: no module offers one, or Claude isn't connected.
var ErrNoAssistant = errors.New("Claude isn't connected")

// Quantity reads a count with its noun, such as "1 domain" or "3 domains".
func Quantity(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// PortalTask is one thing waiting on a client contact, shown on their portal home.
type PortalTask struct {
	// Action is the verb on its button, such as "Pay" or "Sign".
	Action string `json:"action"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Href   string `json:"href"`
	// Urgent marks something late, such as an overdue invoice.
	Urgent bool `json:"urgent"`
}
