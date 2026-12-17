package core

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/schedule"

	"tradehall/core/access"
	"tradehall/core/audit"
	"tradehall/core/catalog"
	"tradehall/core/dashboard"
	"tradehall/core/fields"
	"tradehall/core/integrations"
	"tradehall/core/live"
	"tradehall/core/mailers"
	"tradehall/core/models"
	"tradehall/core/notify"
	"tradehall/core/runs"
	"tradehall/core/search"
	"tradehall/core/signals"
	"tradehall/core/sso"
	"tradehall/core/tools"
)

// Registry is every module the application installed, in install order. It is core's own
// Laravel package: it adds core's migrations and is the service handlers find modules through.
type Registry struct {
	modules []Module
}

// Install returns the packages for Tradehall's core and the given modules, for
// laravel.Options.Packages.
func Install(modules ...Module) []laravel.Package {
	registry := &Registry{modules: modules}
	packages := []laravel.Package{registry}
	for _, module := range modules {
		packages = append(packages, module)
	}

	return packages
}

func (r *Registry) Register(app *laravel.Registrar) error {
	entities := coreEntities()
	for _, module := range r.modules {
		entities = append(entities, module.CustomFields()...)
	}

	app.Services(r)
	app.Services(fields.NewRegistry(entities))
	app.Migrations(migrations...)
	app.Listeners(laravel.Listen(publishFieldChanges), laravel.Listen(live.Store))
	app.Commands(&reencryptCommand{}, &audit.PruneCommand{}, &live.PruneCommand{})
	app.Schedule(func(ctx context.Context, s *schedule.Schedule) {
		s.Command("audit:prune").DailyAt("04:40").WithoutOverlapping()
		s.Command("live:prune").Hourly().WithoutOverlapping()
	})

	return nil
}

// Modules are the installed modules in install order, for a module that looks for others
// implementing one of its own interfaces, such as invoicing.Courier.
func (r *Registry) Modules() []Module {
	return r.modules
}

// RegistryFrom returns the registry of the application ctx carries.
func RegistryFrom(ctx context.Context) *Registry {
	return laravel.ServicesOf[*Registry](ctx)
}

// Assistant is the first installed module that can ask Claude, or nil.
func (r *Registry) Assistant() Assistant {
	for _, module := range r.modules {
		if assistant, ok := module.(Assistant); ok {
			return assistant
		}
	}

	return nil
}

// Texter is the first installed module that can send texts, or nil.
func (r *Registry) Texter() Texter {
	for _, module := range r.modules {
		if texter, ok := module.(Texter); ok {
			return texter
		}
	}

	return nil
}

func (r *Registry) Manifests() []Manifest {
	manifests := []Manifest{}
	for _, module := range r.modules {
		manifests = append(manifests, module.Manifest())
	}

	return manifests
}

// Permissions are every permission a role can hold: core's, then each module's.
func (r *Registry) Permissions() []Permission {
	permissions := corePermissions()
	for _, module := range r.modules {
		permissions = append(permissions, module.Permissions()...)
	}

	return permissions
}

// PortalPermissions are every portal permission the installed modules declare, in install order.
func (r *Registry) PortalPermissions() []Permission {
	permissions := []Permission{}
	for _, module := range r.modules {
		permissions = append(permissions, module.PortalPermissions()...)
	}

	return permissions
}

// HiddenPortalActivity are the modules whose entries the contact's portal home leaves out, because
// none of the portal permissions they follow reach the contact.
func (r *Registry) HiddenPortalActivity(ctx context.Context, user *models.User) ([]string, error) {
	hidden := []string{}
	for _, module := range r.modules {
		keys := []string{}
		if follower, ok := module.(PortalActivity); ok {
			keys = append(keys, follower.PortalActivityPermission())
		} else {
			for _, permission := range module.PortalPermissions() {
				keys = append(keys, permission.Key)
			}
		}
		if len(keys) == 0 {
			continue
		}
		shown := false
		for _, key := range keys {
			allowed, err := access.Permits(ctx, user, key)
			if err != nil {
				return nil, err
			}
			shown = shown || allowed
		}
		if !shown {
			hidden = append(hidden, module.Manifest().ID)
		}
	}

	return hidden, nil
}

func init() {
	models.PortalKeys = func(ctx context.Context) []string {
		keys := []string{}
		for _, permission := range RegistryFrom(ctx).PortalPermissions() {
			keys = append(keys, permission.Key)
		}

		return keys
	}
	models.ClientPermissions = func(ctx context.Context) []string {
		keys := []string{}
		for _, permission := range RegistryFrom(ctx).Permissions() {
			if permission.Resource != "" {
				keys = append(keys, permission.Key)
			}
		}

		return keys
	}
}

// Resources are every kind of record a grant's conditions can test: core's, then each module's.
func (r *Registry) Resources() []access.Resource {
	resources := coreResources()
	for _, module := range r.modules {
		resources = append(resources, module.Resources()...)
	}

	return resources
}

// PermissionGroups are the permissions grouped by who declared them, for the role form.
func (r *Registry) PermissionGroups() []PermissionGroup {
	groups := []PermissionGroup{{Name: "Core", Permissions: corePermissions()}}
	for _, module := range r.modules {
		if permissions := module.Permissions(); len(permissions) > 0 {
			groups = append(groups, PermissionGroup{Name: module.Manifest().Name, Permissions: permissions})
		}
	}

	return groups
}

// SettingsFor returns the settings pages the user may open, core's first.
func (r *Registry) SettingsFor(ctx context.Context, user *models.User) ([]SettingsSection, error) {
	sections := coreSettings()
	for _, module := range r.modules {
		sections = append(sections, module.Settings()...)
	}
	sections = slices.DeleteFunc(sections, func(section SettingsSection) bool {
		return !user.IsStaff() && (section.Group != Account || section.StaffOnly)
	})
	slices.SortStableFunc(sections, func(a, b SettingsSection) int { return a.Group.rank() - b.Group.rank() })

	sections, err := permitted(ctx, user, sections, func(section SettingsSection) string { return section.Permission })
	if err != nil {
		return nil, err
	}

	// A tab whose parent the user can't open takes the parent's place in the menu.
	for i, section := range sections {
		if section.Parent != "" && !slices.ContainsFunc(sections, func(s SettingsSection) bool { return s.Href == section.Parent }) {
			sections[i].Parent = ""
		}
	}

	return sections, nil
}

// NavigationFor returns the sidebar entries the user may open, core's and the modules', sorted by
// group and then order. Staff get the staff sidebar and client contacts the portal's.
func (r *Registry) NavigationFor(ctx context.Context, user *models.User) ([]NavItem, error) {
	items := coreNavigation(user)
	for _, module := range r.modules {
		if user.IsStaff() {
			items = append(items, module.Navigation()...)
		} else {
			items = append(items, module.PortalNavigation()...)
		}
	}
	slices.SortStableFunc(items, func(a, b NavItem) int {
		if rank := a.Group.rank() - b.Group.rank(); rank != 0 {
			return rank
		}
		if a.Group != b.Group {
			return strings.Compare(string(a.Group), string(b.Group))
		}

		return a.Order - b.Order
	})

	items, err := permitted(ctx, user, items, func(item NavItem) string { return item.Permission })
	if err != nil {
		return nil, err
	}

	shown := []NavItem{}
	for _, item := range items {
		if item.Check != nil {
			show, badge, err := item.Check(ctx, user)
			if err != nil {
				return nil, err
			}
			if !show {
				continue
			}
			item.Badge = badge
		}
		if item.Tabs != nil {
			counts, err := item.Tabs(ctx, user)
			if err != nil {
				return nil, err
			}
			item.Badge, item.TabBadges = 0, map[string]int{}
			for link, count := range counts {
				if count > 0 {
					item.Badge += count
					item.TabBadges[link] = count
				}
			}
		}
		shown = append(shown, item)
	}

	return shown, nil
}

// QuickActionsFor returns the quick actions the user may take, core's first. Only staff have them.
func (r *Registry) QuickActionsFor(ctx context.Context, user *models.User) ([]QuickAction, error) {
	if !user.IsStaff() {
		return []QuickAction{}, nil
	}

	actions := coreQuickActions()
	for _, module := range r.modules {
		actions = append(actions, module.QuickActions()...)
	}

	return permitted(ctx, user, actions, func(action QuickAction) string { return action.Permission })
}

// Search runs every search source the user may use, core's first, and returns what they found.
// Only staff search. A source that fails is logged and left out.
func (r *Registry) Search(ctx context.Context, user *models.User, query string) ([]search.Result, error) {
	results := []search.Result{}
	if !user.IsStaff() || strings.TrimSpace(query) == "" {
		return results, nil
	}

	sources := coreSearch()
	for _, module := range r.modules {
		sources = append(sources, module.Search()...)
	}
	sources, err := permitted(ctx, user, sources, func(source search.Source) string { return source.Permission })
	if err != nil {
		return nil, err
	}

	pages, err := r.SettingsFor(ctx, user)
	if err != nil {
		return nil, err
	}
	matched := 0
	for _, page := range pages {
		if matched < search.Limit && page.Matches(query) {
			results = append(results, search.Result{Kind: "Setting", Title: page.Label, Detail: page.Description, Href: page.Href})
			matched++
		}
	}

	for _, source := range sources {
		found, err := source.Find(ctx, user, query)
		if err != nil {
			slog.ErrorContext(ctx, "A search source failed", "error", err)
			continue
		}
		results = append(results, found[:min(len(found), search.Limit)]...)
	}

	return results, nil
}

// Tools are every tool from core and the installed modules.
func (r *Registry) Tools() []tools.Tool {
	all := slices.Concat(coreTools(), archiveTools(), contactTools(), clientStaffTools(), portalAccessTools(), staffTools(), fieldTools(), emailTools(), auditTools())
	for _, module := range r.modules {
		all = append(all, module.Tools()...)
	}

	return all
}

func (r *Registry) Tool(name string) (tools.Tool, bool) {
	all := r.Tools()
	i := slices.IndexFunc(all, func(tool tools.Tool) bool { return tool.Name == name })
	if i < 0 {
		return tools.Tool{}, false
	}

	return all[i], true
}

// ToolsFor returns the tools this user may run. Only staff get tools.
func (r *Registry) ToolsFor(ctx context.Context, user *models.User) ([]tools.Tool, error) {
	if !user.IsStaff() {
		return []tools.Tool{}, nil
	}

	return permitted(ctx, user, r.Tools(), func(tool tools.Tool) string { return tool.Permission })
}

// Call runs a tool as user, checking that they may.
func (r *Registry) Call(ctx context.Context, user *models.User, name string, call tools.Invocation) (any, error) {
	tool, ok := r.Tool(name)
	if !ok {
		return nil, tools.UnknownTool(name)
	}

	ctx = audit.Calling(ctx, user, tool.Name)

	allowed := user.IsStaff()
	if allowed && tool.Permission != "" {
		var err error
		if allowed, err = user.Can(ctx, tool.Permission); err != nil {
			return nil, err
		}
	}
	if !allowed {
		failure := tools.Denied(fmt.Sprintf("%s doesn't have permission to use %s.", user.Name, tool.Name))
		if tool.Effect == tools.Write {
			if err := auditToolCall(ctx, tool, call, failure); err != nil {
				return nil, err
			}
		}

		return nil, failure
	}

	call.User = user
	if tool.Effect != tools.Write {
		return tool.Run(ctx, call)
	}

	ctx, recorded := audit.Tracked(ctx, nil, "")
	value, failure := tool.Run(ctx, call)
	if failure != nil && tools.KindOf(failure) != tools.KindDenied {
		return value, failure
	}
	if failure != nil || !recorded() {
		if err := auditToolCall(ctx, tool, call, failure); err != nil {
			return nil, err
		}
	}

	return value, failure
}

// auditToolCall logs a tool that changed something, or that was refused, unless the change it made
// recorded an entry of its own.
func auditToolCall(ctx context.Context, tool tools.Tool, call tools.Invocation, failure error) error {
	change := audit.Change{
		Action:  "tool.called",
		Summary: "Ran " + tool.Name + " (" + tool.Title + ")",
		Details: map[string]any{"arguments": arguments(call)},
	}
	if failure != nil {
		change.Action = "tool.denied"
		change.Summary = "Was refused " + tool.Name + " (" + tool.Title + ")"
		change.Details["error"] = failure.Error()
	}
	if clientID, ok := change.Details["arguments"].(map[string]any)["client_id"].(float64); ok && clientID > 0 {
		id := int64(clientID)
		change.ClientID = &id
	}

	return audit.Record(ctx, change)
}

func arguments(call tools.Invocation) map[string]any {
	decoded := map[string]any{}
	if len(call.Arguments) > 0 {
		_ = json.Unmarshal(call.Arguments, &decoded)
	}

	return decoded
}

func (r *Registry) Signals() []signals.Kind {
	kinds := []signals.Kind{}
	for _, module := range r.modules {
		kinds = append(kinds, module.Signals()...)
	}

	return kinds
}

// Events are the catalog events core and every module publish.
// Notifications are every kind of phone notification: each signal, then the modules' own kinds.
func (r *Registry) Notifications() []notify.Kind {
	kinds := []notify.Kind{}
	for _, signal := range r.Signals() {
		kinds = append(kinds, notify.Kind{Key: signal.Key, Label: signal.Label, Permission: signal.Permission, Quiet: signal.Quiet})
	}
	for _, module := range r.modules {
		kinds = append(kinds, module.Notifications()...)
	}

	return kinds
}

// Signal finds a signal's kind by its key.
func (r *Registry) Signal(key string) (signals.Kind, bool) {
	for _, kind := range r.Signals() {
		if kind.Key == key {
			return kind, true
		}
	}

	return signals.Kind{}, false
}

func (r *Registry) Events() []catalog.Kind {
	kinds := coreEvents()
	for _, module := range r.modules {
		kinds = append(kinds, module.Events()...)
	}

	return kinds
}

func (r *Registry) Event(key string) (catalog.Kind, bool) {
	kinds := r.Events()
	i := slices.IndexFunc(kinds, func(kind catalog.Kind) bool { return kind.Key == key })
	if i < 0 {
		return catalog.Kind{}, false
	}

	return kinds[i], true
}

// DashboardFor returns the widgets this user may see, from core and every module, in order. A
// source that fails is left out and logged, so one broken module can't take the dashboard down.
func (r *Registry) DashboardFor(ctx context.Context, user *models.User) ([]dashboard.Widget, error) {
	sources := coreDashboard()
	for _, module := range r.modules {
		sources = append(sources, module.Dashboard()...)
	}
	slices.SortStableFunc(sources, func(a, b dashboard.Source) int { return a.Order - b.Order })

	sources, err := permitted(ctx, user, sources, func(source dashboard.Source) string { return source.Permission })
	if err != nil {
		return nil, err
	}

	widgets := []dashboard.Widget{}
	for _, source := range sources {
		loaded, err := source.Load(ctx, user)
		if err != nil {
			slog.ErrorContext(ctx, "A dashboard source failed to load", "error", err)
			continue
		}
		widgets = append(widgets, loaded...)
	}

	return widgets, nil
}

// RunsFor returns the run sources this user may see, in install order.
func (r *Registry) RunsFor(ctx context.Context, user *models.User) ([]runs.Source, error) {
	sources := []runs.Source{}
	for _, module := range r.modules {
		sources = append(sources, module.Runs()...)
	}

	return permitted(ctx, user, sources, func(source runs.Source) string { return source.Permission })
}

func (r *Registry) InvoiceActionsFor(ctx context.Context, invoiceID int64) []Link {
	links := []Link{}
	for _, module := range r.modules {
		for _, action := range module.InvoiceActions() {
			if action.Show != nil && !action.Show(ctx) {
				continue
			}
			links = append(links, Link{
				Label: action.Label,
				Href:  strings.ReplaceAll(action.Path, "{invoice}", strconv.FormatInt(invoiceID, 10)),
			})
		}
	}

	return links
}

// PortalTasksFor lists what's waiting on the contact across every module, urgent ones first.
func (r *Registry) PortalTasksFor(ctx context.Context, user *models.User) ([]PortalTask, error) {
	tasks := []PortalTask{}
	for _, module := range r.modules {
		found, err := module.PortalTasks(ctx, user)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, found...)
	}
	slices.SortStableFunc(tasks, func(a, b PortalTask) int {
		switch {
		case a.Urgent == b.Urgent:
			return 0
		case a.Urgent:
			return -1
		default:
			return 1
		}
	})

	return tasks, nil
}

func (r *Registry) ClientTabsFor(ctx context.Context, user *models.User, clientID int64) ([]Link, error) {
	tabs := []ClientTab{}
	for _, module := range r.modules {
		tabs = append(tabs, module.ClientTabs()...)
	}
	slices.SortStableFunc(tabs, func(a, b ClientTab) int {
		if rank := a.Group.rank() - b.Group.rank(); rank != 0 {
			return rank
		}
		if a.Group != b.Group {
			return strings.Compare(string(a.Group), string(b.Group))
		}
		return a.Order - b.Order
	})

	tabs, err := permitted(ctx, user, tabs, func(tab ClientTab) string { return tab.Permission })
	if err != nil {
		return nil, err
	}

	links := []Link{}
	for _, tab := range tabs {
		link := Link{
			Label: tab.Label,
			Href:  strings.ReplaceAll(tab.Path, "{client}", strconv.FormatInt(clientID, 10)),
			Group: string(tab.Group),
		}
		if tab.Summary != nil {
			summary, err := tab.Summary(ctx, user, clientID)
			if err != nil {
				return nil, err
			}
			link.Summary = &summary
			link.Optional = tab.Optional
		}
		links = append(links, link)
	}

	return links, nil
}

func permitted[T any](ctx context.Context, user *models.User, items []T, permission func(T) string) ([]T, error) {
	allowed := []T{}
	for _, item := range items {
		visible := true
		if key := permission(item); key != "" {
			var err error
			if visible, err = access.Permits(ctx, user, key); err != nil {
				return nil, err
			}
		}
		if visible {
			allowed = append(allowed, item)
		}
	}

	return allowed, nil
}

// Integrations are every card for Settings > Integrations: core's, then each module's.
func (r *Registry) Integrations() []integrations.Integration {
	all := []integrations.Integration{mailers.Integration(), sso.Integration()}
	for _, module := range r.modules {
		all = append(all, module.Integrations()...)
	}

	return all
}

// IntegrationsFor returns the cards the user may see and change.
func (r *Registry) IntegrationsFor(ctx context.Context, user *models.User) ([]integrations.Integration, error) {
	return permitted(ctx, user, r.Integrations(), func(i integrations.Integration) string { return i.Permission })
}

// EncryptedColumns are core's encrypted columns, then each module's.
func (r *Registry) EncryptedColumns() []EncryptedColumn {
	columns := []EncryptedColumn{
		{Table: "users", Column: "two_factor_secret"},
		{Table: "users", Column: "two_factor_recovery_codes"},
		{Table: "users", Column: "two_factor_code"},
	}
	for _, module := range r.modules {
		columns = append(columns, module.EncryptedColumns()...)
	}

	return columns
}
