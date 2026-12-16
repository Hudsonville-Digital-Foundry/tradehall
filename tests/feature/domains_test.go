package feature_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/webtest"

	"tradehall/core"
	"tradehall/core/catalog"
	"tradehall/core/models"
	"tradehall/core/tools"
	"tradehall/modules/cloudflare"
	"tradehall/modules/domains"
	"tradehall/tests"
)

const cfToken = "cf-test-token-abcd1234"

// fakeCloudflare answers the Cloudflare API from fields a test changes between syncs.
type fakeCloudflare struct {
	mu            sync.Mutex
	registrations []map[string]any
	zones         []map[string]any
	records       map[string][]map[string]any
	// refuse lists paths, such as "/registrar/registrations", that answer 403.
	refuse []string
	// accountless makes the token behave like one without Account Settings Read: Cloudflare lists
	// no account for it and refuses the account's details.
	accountless bool
	// graphql answers the GraphQL Analytics API; nil answers every query as not authorized.
	graphql func(query string, variables map[string]any) any
	api     *httpclienttest.Fake
}

func cloudflareResult(result any) httpclienttest.Response {
	return httpclienttest.JSON(map[string]any{
		"success": true, "errors": []any{}, "result": result,
		"result_info": map[string]any{"page": 1, "total_pages": 1, "cursor": ""},
	})
}

func newFakeCloudflare(c *laraveltest.Client) *fakeCloudflare {
	f := &fakeCloudflare{records: map[string][]map[string]any{}}
	f.api = httpclienttest.New(c).PreventStrayRequests().Respond("api.cloudflare.com/*", httpclienttest.AnswerFunc(f.answer))

	return f
}

func (f *fakeCloudflare) answer(req *httpclienttest.Request) httpclienttest.Answer {
	f.mu.Lock()
	defer f.mu.Unlock()

	if req.Header.Get("Authorization") != "Bearer "+cfToken {
		return httpclienttest.JSON(map[string]any{"success": false, "errors": []map[string]any{{"code": 1000, "message": "Invalid API Token"}}}).WithStatus(http.StatusUnauthorized)
	}
	path := strings.TrimPrefix(strings.SplitN(req.URL, "?", 2)[0], "https://api.cloudflare.com/client/v4")
	for _, refused := range f.refuse {
		if strings.Contains(path, refused) {
			return httpclienttest.JSON(map[string]any{"success": false, "errors": []map[string]any{{"code": 10000, "message": "Authentication error"}}}).WithStatus(http.StatusForbidden)
		}
	}
	switch {
	case path == "/user/tokens/verify":
		return cloudflareResult(map[string]any{"id": "tok1", "status": "active"})
	case f.accountless && path == "/accounts":
		return cloudflareResult([]map[string]any{})
	case f.accountless && path == "/accounts/acc1":
		return httpclienttest.JSON(map[string]any{"success": false, "errors": []map[string]any{{"code": 9109, "message": "Unauthorized to access requested resource"}}}).WithStatus(http.StatusForbidden)
	case path == "/accounts":
		return cloudflareResult([]map[string]any{{"id": "acc1", "name": "McNees Media"}})
	case path == "/accounts/acc1":
		return cloudflareResult(map[string]any{"id": "acc1", "name": "McNees Media"})
	case path == "/accounts/acc1/registrar/registrations":
		return f.registrationPage(req.URL)
	case path == "/zones":
		name := ""
		if parts := strings.SplitN(req.URL, "?", 2); len(parts) == 2 {
			if query, err := url.ParseQuery(parts[1]); err == nil {
				name = query.Get("name")
			}
		}
		zones := []map[string]any{}
		for _, zone := range f.zones {
			if name == "" || zone["name"] == name {
				zones = append(zones, zone)
			}
		}
		return cloudflareResult(zones)
	case path == "/graphql":
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil || f.graphql == nil {
			return httpclienttest.JSON(map[string]any{"data": nil, "errors": []map[string]any{{"message": "not authorized for that account"}}})
		}
		return httpclienttest.JSON(map[string]any{"data": f.graphql(body.Query, body.Variables), "errors": nil})
	case strings.HasSuffix(path, "/settings/ssl"):
		return cloudflareResult(map[string]any{"id": "ssl", "value": "strict"})
	case strings.HasSuffix(path, "/dnssec"):
		return cloudflareResult(map[string]any{"status": "active"})
	case strings.HasSuffix(path, "/dns_records"):
		zone := strings.Split(path, "/")[2]
		records := f.records[zone]
		if records == nil {
			records = []map[string]any{}
		}
		return cloudflareResult(records)
	}

	return httpclienttest.Status(http.StatusNotFound)
}

// registrationPage pages the registrations by cursor the way the Registrar API does: at most 50 at
// a time, with the next page's cursor in result_info and an empty cursor on the last page.
func (f *fakeCloudflare) registrationPage(rawURL string) httpclienttest.Answer {
	query := url.Values{}
	if parts := strings.SplitN(rawURL, "?", 2); len(parts) == 2 {
		query, _ = url.ParseQuery(parts[1])
	}
	perPage := 20
	if value := query.Get("per_page"); value != "" {
		perPage, _ = strconv.Atoi(value)
	}
	if perPage < 1 || perPage > 50 {
		return httpclienttest.JSON(map[string]any{"success": false, "errors": []map[string]any{{"code": 10000, "message": "per_page must be between 1 and 50"}}}).WithStatus(http.StatusBadRequest)
	}
	start := 0
	if cursor := query.Get("cursor"); cursor != "" {
		start, _ = strconv.Atoi(strings.TrimPrefix(cursor, "after-"))
	}
	end := min(start+perPage, len(f.registrations))
	page := f.registrations[min(start, end):end]
	if page == nil {
		page = []map[string]any{}
	}
	next := ""
	if end < len(f.registrations) {
		next = "after-" + strconv.Itoa(end)
	}

	return httpclienttest.JSON(map[string]any{
		"success": true, "errors": []any{}, "result": page,
		"result_info": map[string]any{"count": len(page), "per_page": perPage, "cursor": next},
	})
}

func (f *fakeCloudflare) set(change func(f *fakeCloudflare)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func registrationFor(name string, expires time.Time, autoRenew bool) map[string]any {
	return map[string]any{
		"domain_name": name, "status": "active", "created_at": "2021-03-14T10:00:00Z",
		"expires_at": expires.UTC().Format(time.RFC3339), "auto_renew": autoRenew, "locked": true, "privacy_mode": "redaction",
	}
}

func zoneFor(id, name string) map[string]any {
	return map[string]any{
		"id": id, "name": name, "status": "active", "name_servers": []string{"ada.ns.cloudflare.com", "bob.ns.cloudflare.com"},
		"original_registrar": nil, "plan": map[string]any{"name": "Free Website"}, "account": map[string]any{"id": "acc1", "name": "McNees Media"},
	}
}

// connect connects the fake account through the settings page and returns its connection.
func connect(t *testing.T, c *laraveltest.Client) cloudflare.Connection {
	t.Helper()
	c.ActingAs(tests.Owner(c)).PostJSON("/settings/cloudflare/connections", map[string]any{"name": "McNees Media", "token": cfToken}).
		AssertRedirect("/settings/cloudflare")
	connection, err := model.Query[cloudflare.Connection]().OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return connection
}

func domainNamed(t *testing.T, c *laraveltest.Client, name string) domains.Domain {
	t.Helper()
	domain, err := model.Query[domains.Domain]().WhereEq("name", name).First(c.Context())
	if err != nil {
		t.Fatalf("no domain %s: %v", name, err)
	}

	return domain
}

func TestConnectingCloudflareChecksTheTokenAndSyncsDomains(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("parked.dev", time.Now().AddDate(0, 0, 20), false),
		}
		f.zones = []map[string]any{zoneFor("z1", "whitfield.com"), zoneFor("z2", "elsewhere.org")}
		f.records["z1"] = []map[string]any{
			{"type": "A", "name": "whitfield.com", "content": "203.0.113.10", "proxied": true, "ttl": 1},
			{"type": "TXT", "name": "whitfield.com", "content": "google-site-verification=secret", "proxied": false, "ttl": 1},
		}
	})

	c.ActingAs(tests.StaffWith(c, domains.ViewPermission)).PostJSON("/settings/cloudflare/connections", map[string]any{"name": "x", "token": cfToken}).AssertForbidden()
	c.ActingAs(tests.Owner(c)).From("/settings/cloudflare").PostJSON("/settings/cloudflare/connections", map[string]any{"name": "x", "token": "wrong"}).AssertInvalid("token")
	c.AssertDatabaseCount("cloudflare_connections", 0)

	connection := connect(t, c)
	if connection.TokenHint != "1234" || connection.Token.Value != cfToken || len(connection.Accounts.V) != 1 {
		t.Fatalf("the connection kept %+v", connection)
	}
	raw, err := db.Table("cloudflare_connections").Value[string](c.Context(), "token")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, cfToken) {
		t.Fatal("the token was stored unencrypted")
	}

	c.AssertDatabaseHas("domain_syncs", db.Values{"connection_id": connection.ID, "status": domains.Succeeded, "trigger": "connected", "found": 3, "added": 3})
	whitfield := domainNamed(t, c, "whitfield.com")
	if whitfield.Registrar != domains.Cloudflare || whitfield.AutoRenew == nil || !*whitfield.AutoRenew || whitfield.ZoneID == nil ||
		whitfield.SSLMode == nil || *whitfield.SSLMode != "strict" || len(whitfield.DNSRecords.V) != 2 || len(whitfield.NameServers.V) != 2 {
		t.Fatalf("whitfield.com synced as %+v", whitfield)
	}
	if elsewhere := domainNamed(t, c, "elsewhere.org"); elsewhere.Registrar != domains.Elsewhere || elsewhere.ExpiresOn != nil {
		t.Fatalf("a zone without a registration synced as %+v", elsewhere)
	}
	if parked := domainNamed(t, c, "parked.dev"); parked.ZoneID != nil || parked.ExpiresOn == nil {
		t.Fatalf("a registration without a zone synced as %+v", parked)
	}

	res := c.ActingAs(tests.StaffWith(c, domains.ViewPermission)).Get("/domains?view=renewals")
	tests.Page(res, "Domains/Index")
	if rows := res.Prop[[]map[string]any]("domains"); len(rows) != 1 || rows[0]["name"] != "parked.dev" {
		t.Fatalf("the renewals view listed %v", rows)
	}
	if strings.Contains(res.Body, cfToken) {
		t.Fatal("the domains page carried the token")
	}
	c.ActingAs(tests.StaffWith(c, "clients.view")).Get("/domains").AssertForbidden()

	settings := c.ActingAs(tests.Owner(c)).Get("/settings/domains")
	tests.Page(settings, "Domains/Settings").AssertInertiaMatches(func(props *webtest.JSON) { props.Count("connections", 1) })
	if strings.Contains(settings.Body, cfToken) {
		t.Fatal("the settings page carried the token")
	}
	if dashboard := c.ActingAs(tests.Owner(c)).Get("/"); !strings.Contains(dashboard.Body, "parked.dev") {
		t.Fatal("the dashboard didn't list the domain renewing in 20 days")
	}
	c.ActingAs(tests.Owner(c)).Get("/search?q=whitf").AssertJSONFragment(map[string]any{"kind": "Domain", "title": "whitfield.com"})
}

func TestATokenWithoutAccountSettingsReadStillConnects(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.accountless = true
		f.registrations = []map[string]any{registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true)}
		f.zones = []map[string]any{zoneFor("z1", "whitfield.com")}
	})

	// Without an account ID, the accounts come from the token's zones.
	connection := connect(t, c)
	if len(connection.Accounts.V) != 1 || connection.Accounts.V[0].ID != "acc1" || connection.Accounts.V[0].Name != "McNees Media" {
		t.Fatalf("the connection found accounts %+v", connection.Accounts.V)
	}
	c.AssertDatabaseHas("domain_syncs", db.Values{"connection_id": connection.ID, "status": domains.Succeeded, "found": 1})

	// With an account ID, reading its zones or registrations proves the token reaches it.
	c.ActingAs(tests.Owner(c)).PostJSON("/settings/cloudflare/connections", map[string]any{"name": "By ID", "token": cfToken, "account_id": "acc1"}).
		AssertRedirect("/settings/cloudflare")
	cf.set(func(f *fakeCloudflare) { f.zones = []map[string]any{} })
	c.ActingAs(tests.Owner(c)).PostJSON("/settings/cloudflare/connections", map[string]any{"name": "Registrar only", "token": cfToken, "account_id": "acc1"}).
		AssertRedirect("/settings/cloudflare")
	c.AssertDatabaseCount("cloudflare_connections", 3)

	// A token that reaches nothing says which permissions to add.
	cf.set(func(f *fakeCloudflare) { f.refuse = []string{"/registrar/registrations"} })
	res := c.ActingAs(tests.Owner(c)).From("/settings/cloudflare").PostJSON("/settings/cloudflare/connections", map[string]any{"name": "x", "token": cfToken, "account_id": "acc1"})
	res.AssertInvalid("account_id")
	if !strings.Contains(res.Body, "Registrar Domains") {
		t.Fatalf("the refusal didn't name the permission: %s", res.Body)
	}
	res = c.ActingAs(tests.Owner(c)).From("/settings/cloudflare").PostJSON("/settings/cloudflare/connections", map[string]any{"name": "x", "token": cfToken})
	res.AssertInvalid("token")
	if !strings.Contains(res.Body, "Account Settings") {
		t.Fatalf("the refusal didn't name the permission: %s", res.Body)
	}
	res = c.ActingAs(tests.Owner(c)).From("/settings/cloudflare").PostJSON("/settings/cloudflare/connections", map[string]any{"name": "x", "token": "wrong"})
	res.AssertInvalid("token")
	if !strings.Contains(res.Body, "doesn't accept this token") {
		t.Fatalf("a wrong token was reported as %s", res.Body)
	}
	c.AssertDatabaseCount("cloudflare_connections", 3)
}

func TestSyncsReadEveryPageOfRegistrations(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		for i := range 120 {
			f.registrations = append(f.registrations, registrationFor(fmt.Sprintf("site%03d.com", i), time.Now().AddDate(0, 0, 200), true))
		}
	})

	connection := connect(t, c)
	c.AssertDatabaseHas("domain_syncs", db.Values{"connection_id": connection.ID, "status": domains.Succeeded, "found": 120, "added": 120})
	domainNamed(t, c, "site000.com")
	domainNamed(t, c, "site119.com")
}

func TestSyncsReportChangesWarningsAndMissingDomains(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("gone.net", time.Now().AddDate(0, 0, 90), true),
		}
		f.zones = []map[string]any{zoneFor("z1", "whitfield.com")}
	})
	connection := connect(t, c)
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "domains.domain_found" })

	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), false)}
		f.refuse = []string{"/settings/ssl"}
	})
	if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
		t.Fatal(err)
	}

	events.AssertDispatched(func(e catalog.Event) bool {
		changes, _ := e.Data["changes"].(map[string]domains.Change)
		return e.Key == "domains.domain_changed" && changes["auto_renew"].From == true && changes["auto_renew"].To == false
	})
	if gone := domainNamed(t, c, "gone.net"); gone.MissingSince == nil {
		t.Fatal("a domain no longer in the account wasn't marked missing")
	}
	run, err := model.Query[domains.Sync]().OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != domains.Succeeded || len(run.Warnings.V) != 1 || !strings.Contains(run.Warnings.V[0], "Zone Settings") {
		t.Fatalf("the sync with a refused SSL read ended %s with warnings %v", run.Status, run.Warnings.V)
	}

	// A token Cloudflare stops accepting fails the sync, which monitoring offers to retry.
	cf.set(func(f *fakeCloudflare) { f.refuse = []string{"/"} })
	if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
		t.Fatal(err)
	}
	failed, err := model.Query[domains.Sync]().OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domains.Failed || failed.Error == nil {
		t.Fatalf("the refused sync ended %s", failed.Status)
	}
	c.AssertDatabaseHas("cloudflare_connections", db.Values{"id": connection.ID, "last_error": *failed.Error})

	cf.set(func(f *fakeCloudflare) { f.refuse = nil })
	c.ActingAs(tests.Owner(c)).Post(fmt.Sprintf("/monitoring/runs/domains/%d/retries", failed.ID), nil)
	c.AssertDatabaseHas("domain_syncs", db.Values{"trigger": "retry", "status": domains.Succeeded})
	c.AssertDatabaseHas("cloudflare_connections", db.Values{"id": connection.ID, "last_error": nil})
}

func TestClientsSeeOnlyTheirVisibleDomainsAndChosenSections(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("hidden.com", time.Now().AddDate(0, 0, 200), true),
		}
		f.zones = []map[string]any{zoneFor("z1", "whitfield.com")}
		f.records["z1"] = []map[string]any{
			{"type": "A", "name": "whitfield.com", "content": "203.0.113.10", "proxied": true, "ttl": 1},
			{"type": "TXT", "name": "whitfield.com", "content": "google-site-verification=secret", "proxied": false, "ttl": 1},
		}
	})
	connect(t, c)
	client, other := tests.Client(c), tests.Client(c)
	contact, stranger := tests.ContactOf(c, client), tests.ContactOf(c, other)
	whitfield, hidden := domainNamed(t, c, "whitfield.com"), domainNamed(t, c, "hidden.com")

	c.ActingAs(tests.StaffWith(c, domains.ViewPermission)).PutJSON(fmt.Sprintf("/domains/%d", whitfield.ID), map[string]any{"client_id": client.ID}).AssertForbidden()
	c.ActingAs(tests.Owner(c)).PutJSON(fmt.Sprintf("/domains/%d", whitfield.ID), map[string]any{
		"client_id": client.ID, "portal_visible": true, "portal_fields": []string{"registration", "dns"}, "registrant": "Whitfield LLC",
	}).AssertRedirect(fmt.Sprintf("/domains/%d", whitfield.ID))
	c.ActingAs(tests.Owner(c)).From(fmt.Sprintf("/domains/%d", hidden.ID)).PutJSON(fmt.Sprintf("/domains/%d", hidden.ID), map[string]any{
		"client_id": client.ID, "portal_visible": false, "portal_fields": []string{"passwords"},
	}).AssertInvalid("portal_fields")
	c.ActingAs(tests.Owner(c)).PutJSON(fmt.Sprintf("/domains/%d", hidden.ID), map[string]any{"client_id": client.ID, "portal_visible": false})
	c.AssertDatabaseHas("activities", db.Values{"client_id": client.ID, "module": "domains"})

	res := c.ActingAs(contact).Get("/portal/domains")
	tests.Page(res, "Domains/Portal/Index")
	if list := res.Prop[[]map[string]any]("domains"); len(list) != 1 || list[0]["name"] != "whitfield.com" {
		t.Fatalf("the portal listed %v", list)
	}

	page := c.ActingAs(contact).Get(fmt.Sprintf("/portal/domains/%d", whitfield.ID))
	tests.Page(page, "Domains/Portal/Show")
	page.AssertProp("domain.registration.registrant", "Whitfield LLC").AssertPropMissing("domain.security").AssertPropMissing("domain.name_servers")
	if strings.Contains(page.Body, "google-site-verification") || strings.Contains(page.Body, cfToken) || strings.Contains(page.Body, "McNees Media") {
		t.Fatal("the portal page showed a TXT value, the token, or the Cloudflare account")
	}
	if records := page.Prop[[]map[string]any]("domain.dns_records"); len(records) != 2 {
		t.Fatalf("the portal showed records %v", records)
	}

	c.ActingAs(contact).Get(fmt.Sprintf("/portal/domains/%d", hidden.ID)).AssertNotFound()
	c.ActingAs(stranger).Get(fmt.Sprintf("/portal/domains/%d", whitfield.ID)).AssertNotFound()
	c.ActingAs(stranger).Get("/portal/domains").AssertOK()

	tests.Page(c.ActingAs(tests.Owner(c)).Get(fmt.Sprintf("/clients/%d/domains", client.ID)), "Domains/ClientTab").
		AssertInertiaMatches(func(props *webtest.JSON) { props.Count("domains", 2) })
}

func TestRemindersFireOncePerThresholdAndOnExpiry(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("soon.com", time.Now().AddDate(0, 0, 25), false),
			registrationFor("later.com", time.Now().AddDate(0, 0, 300), true),
		}
	})
	connect(t, c)
	soon := domainNamed(t, c, "soon.com")

	expiring := func(threshold int) func(e catalog.Event) bool {
		return func(e catalog.Event) bool {
			return e.Key == "domains.domain_expiring" && e.Data["threshold"] == threshold
		}
	}

	if fired, err := domains.Remind(c.Context()); err != nil || fired != 1 {
		t.Fatalf("the first run fired %d reminders: %v", fired, err)
	}
	events.AssertDispatched(expiring(30))
	if fired, _ := domains.Remind(c.Context()); fired != 0 {
		t.Fatalf("running again the same day fired %d more", fired)
	}

	c.Travel(20 * 24 * time.Hour)
	if fired, _ := domains.Remind(c.Context()); fired != 1 {
		t.Fatalf("crossing 7 days fired %d", fired)
	}
	events.AssertDispatched(expiring(7))

	c.Travel(10 * 24 * time.Hour)
	if fired, _ := domains.Remind(c.Context()); fired != 1 {
		t.Fatalf("expiring fired %d", fired)
	}
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "domains.domain_expired" })
	c.AssertDatabaseHas("domain_reminders", db.Values{"domain_id": soon.ID, "days": 0})
	c.AssertDatabaseMissing("domain_reminders", db.Values{"domain_id": domainNamed(t, c, "later.com").ID})
}

func TestDomainToolsListAndAssign(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{registrationFor("whitfield.com", time.Now().AddDate(0, 0, 10), false)}
	})
	connect(t, c)
	client := tests.Client(c)
	domain := domainNamed(t, c, "whitfield.com")

	result := runTool(t, c, tests.Owner(c), "domains_list", map[string]any{"expiring_within_days": 30})
	if !strings.Contains(result, "whitfield.com") || strings.Contains(result, cfToken) {
		t.Fatalf("domains_list answered %s", result)
	}
	runTool(t, c, tests.Owner(c), "domains_assign", map[string]any{"domain_id": domain.ID, "client_id": client.ID})
	c.AssertDatabaseHas("domains", db.Values{"id": domain.ID, "client_id": client.ID, "portal_visible": true})
}

// runTool calls a tool as user, as an agent or MCP client would, and returns its JSON result.
func runTool(t *testing.T, c *laraveltest.Client, user *models.User, name string, arguments map[string]any) string {
	t.Helper()
	encoded, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}
	result, err := core.RegistryFrom(c.Context()).Call(c.Context(), user, name, tools.Invocation{Arguments: jsontext.Value(encoded)})
	if err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	out, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}

	return string(out)
}

func TestRenewalsGoOnTheClientsNextInvoiceOnce(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	cf := newFakeCloudflare(c)
	expires := time.Now().AddDate(0, 0, 20)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", expires, true),
			registrationFor("cheap.dev", expires, true),
			registrationFor("orphan.net", expires, true),
		}
		f.zones = []map[string]any{zoneFor("z1", "whitfield.com"), zoneFor("z2", "elsewhere.org")}
	})
	connection := connect(t, c)
	client := tests.Client(c)
	owner := tests.Owner(c)

	c.ActingAs(owner).From("/settings/domains").PutJSON("/settings/domains", map[string]any{
		"reminder_days": []int{30}, "bill_renewals": true, "renewal_price": "abc",
	}).AssertInvalid("renewal_price")
	c.ActingAs(owner).PutJSON("/settings/domains", map[string]any{
		"reminder_days": []int{30}, "bill_renewals": true, "renewal_price": "25", "renewal_markup": "50%",
	}).AssertRedirect("/settings/domains")

	whitfield, cheap := domainNamed(t, c, "whitfield.com"), domainNamed(t, c, "cheap.dev")
	c.ActingAs(owner).PutJSON(fmt.Sprintf("/domains/%d", whitfield.ID), map[string]any{
		"client_id": client.ID, "bill_renewals": true, "renewal_cost": "10.44",
	}).AssertRedirect(fmt.Sprintf("/domains/%d", whitfield.ID))
	c.ActingAs(owner).PutJSON(fmt.Sprintf("/domains/%d", cheap.ID), map[string]any{
		"client_id": client.ID, "bill_renewals": false,
	})

	// Cloudflare renews all three for two years. The same date seen again bills nothing more.
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", expires.AddDate(2, 0, 0), true),
			registrationFor("cheap.dev", expires.AddDate(2, 0, 0), true),
			registrationFor("orphan.net", expires.AddDate(2, 0, 0), true),
		}
	})
	for range 2 {
		if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
			t.Fatal(err)
		}
	}

	items, err := model.Query[models.BillableItem]().WhereEq("source", "domains").Get(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ClientID != client.ID || !items[0].Quantity.Equal(numeric.FromInt(2)) ||
		!items[0].UnitPrice.Equal(numeric.MustParse("15.66")) || !strings.Contains(items[0].Description, "whitfield.com (2 years") {
		t.Fatalf("renewals billed %+v", items)
	}
	c.AssertDatabaseHas("domain_renewals", db.Values{"domain_id": cheap.ID, "skipped": "Not billed for this domain"})
	c.AssertDatabaseHas("domain_renewals", db.Values{"domain_id": domainNamed(t, c, "orphan.net").ID, "skipped": "No client assigned"})
	events.AssertDispatched(func(e catalog.Event) bool {
		return e.Key == "domains.domain_renewed" && e.Data["billed"] == true && e.Data["years"] == 2
	})

	// A domain registered elsewhere renews when staff move its date forward, at the default price.
	elsewhere := domainNamed(t, c, "elsewhere.org")
	path := fmt.Sprintf("/domains/%d", elsewhere.ID)
	first := time.Now().AddDate(0, 1, 0).Format("2006-01-02")
	c.ActingAs(owner).PutJSON(path, map[string]any{"client_id": client.ID, "bill_renewals": true, "expires_on": first})
	c.ActingAs(owner).PutJSON(path, map[string]any{
		"client_id": client.ID, "bill_renewals": true, "expires_on": time.Now().AddDate(1, 1, 0).Format("2006-01-02"),
	}).AssertRedirect(path)
	manual, err := model.Query[models.BillableItem]().WhereEq("source", "domains").OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !manual.UnitPrice.Equal(numeric.FromInt(25)) || !manual.Quantity.Equal(numeric.FromInt(1)) || !strings.Contains(manual.Description, "elsewhere.org") {
		t.Fatalf("the hand-entered renewal billed %+v", manual)
	}

	page := c.ActingAs(owner).Get(path)
	tests.Page(page, "Domains/Show")
	if renewals := page.Prop[[]map[string]any]("renewals"); len(renewals) != 1 || renewals[0]["billable_item_id"] == nil {
		t.Fatalf("the domain page showed renewals %v", renewals)
	}
}

func TestExcludedDomainsAreLeftAloneUntilIncluded(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	cf := newFakeCloudflare(c)
	expires := time.Now().AddDate(0, 0, 20)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("arborlane.app", expires, false),
		}
		f.zones = []map[string]any{zoneFor("z1", "arborlane.app")}
	})
	connection := connect(t, c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	c.ActingAs(owner).PutJSON("/settings/domains", map[string]any{"reminder_days": []int{30}, "bill_renewals": true, "renewal_price": "25"}).
		AssertRedirect("/settings/domains")
	arbor := domainNamed(t, c, "arborlane.app")
	path := fmt.Sprintf("/domains/%d", arbor.ID)
	c.ActingAs(owner).PutJSON(path, map[string]any{"client_id": client.ID, "portal_visible": true, "bill_renewals": true}).AssertRedirect(path)

	c.ActingAs(tests.StaffWith(c, domains.ViewPermission)).PostJSON(path+"/exclusion", map[string]any{}).AssertForbidden()
	c.ActingAs(owner).From(path).PostJSON(path+"/exclusion", map[string]any{}).AssertRedirect(path)
	c.AssertDatabaseHas("domains", db.Values{"id": arbor.ID, "excluded_by": owner.ID})

	// Syncs leave it alone: a renewal and a transfer out change nothing, bill nothing, and don't mark it missing.
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("arborlane.app", expires.AddDate(1, 0, 0), true),
		}
	})
	if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
		t.Fatal(err)
	}
	c.AssertDatabaseHas("domain_syncs", db.Values{"trigger": "manual", "status": domains.Succeeded, "found": 1})
	if excluded := domainNamed(t, c, "arborlane.app"); excluded.ExpiresOn.String() != date.Of(expires.UTC()).String() ||
		*excluded.AutoRenew || excluded.MissingSince != nil {
		t.Fatalf("the sync changed the excluded domain: %+v", excluded)
	}
	c.AssertDatabaseCount("domain_renewals", 0)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{registrationFor("whitfield.com", time.Now().AddDate(0, 0, 200), true)}
		f.zones = []map[string]any{}
	})
	if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
		t.Fatal(err)
	}
	if domainNamed(t, c, "arborlane.app").MissingSince != nil {
		t.Fatal("the excluded domain was marked missing")
	}

	// No reminders, dashboard entry, client tab, or portal page.
	if fired, err := domains.Remind(c.Context()); err != nil || fired != 0 {
		t.Fatalf("reminders fired %d for an excluded domain: %v", fired, err)
	}
	events.AssertNotDispatched(func(e catalog.Event) bool { return e.Key == "domains.domain_renewed" })
	if dashboard := c.ActingAs(owner).Get("/"); strings.Contains(dashboard.Body, "Domains renewing in 30 days") {
		t.Fatal("the dashboard's renewals listed the excluded domain")
	}
	if rows := tests.Page(c.ActingAs(owner).Get("/domains"), "Domains/Index").Prop[[]map[string]any]("domains"); len(rows) != 1 || rows[0]["name"] != "whitfield.com" {
		t.Fatalf("the domains list showed %v", rows)
	}
	excludedView := tests.Page(c.ActingAs(owner).Get("/domains?view=excluded"), "Domains/Index")
	if rows := excludedView.Prop[[]map[string]any]("domains"); len(rows) != 1 || rows[0]["name"] != "arborlane.app" {
		t.Fatalf("the excluded view showed %v", rows)
	}
	if rows := tests.Page(c.ActingAs(owner).Get("/clients/"+itoa(client.ID)+"/domains"), "Domains/ClientTab").Prop[[]map[string]any]("domains"); len(rows) != 0 {
		t.Fatalf("the client tab showed %v", rows)
	}
	contact := tests.ContactOf(c, client)
	c.ActingAs(contact).Get(fmt.Sprintf("/portal/domains/%d", arbor.ID)).AssertNotFound()
	if list := runTool(t, c, owner, "domains_list", map[string]any{}); strings.Contains(list, "arborlane.app") {
		t.Fatalf("domains_list showed the excluded domain: %s", list)
	}
	if list := runTool(t, c, owner, "domains_list", map[string]any{"excluded": true}); !strings.Contains(list, "arborlane.app") || strings.Contains(list, "whitfield.com") {
		t.Fatalf("domains_list excluded answered %s", list)
	}

	// Including it again, here through the tool, lets the next sync bring it up to date.
	runTool(t, c, owner, "domains_include", map[string]any{"domain_id": arbor.ID})
	c.AssertDatabaseHas("domains", db.Values{"id": arbor.ID, "excluded_at": nil})
	cf.set(func(f *fakeCloudflare) {
		f.registrations = append(f.registrations, registrationFor("arborlane.app", expires.AddDate(1, 0, 0), true))
	})
	if _, err := domains.QueueSync(c.Context(), connection, "manual", nil); err != nil {
		t.Fatal(err)
	}
	if included := domainNamed(t, c, "arborlane.app"); !*included.AutoRenew {
		t.Fatalf("the sync didn't update the included domain: %+v", included)
	}
	c.ActingAs(contact).Get(fmt.Sprintf("/portal/domains/%d", arbor.ID)).AssertOK()

	runTool(t, c, owner, "domains_exclude", map[string]any{"domain_id": arbor.ID})
	if domainNamed(t, c, "arborlane.app").ExcludedAt == nil {
		t.Fatal("domains_exclude didn't exclude the domain")
	}
}

func TestMarkupCapAndBillingTool(t *testing.T) {
	c := tests.New(t)
	cf := newFakeCloudflare(c)
	cf.set(func(f *fakeCloudflare) {
		f.registrations = []map[string]any{
			registrationFor("plain.com", time.Now().AddDate(0, 0, 200), true),
			registrationFor("premium.games", time.Now().AddDate(0, 0, 200), true),
		}
	})
	connect(t, c)
	owner := tests.Owner(c)

	c.ActingAs(owner).From("/settings/domains").PutJSON("/settings/domains", map[string]any{
		"reminder_days": []int{30}, "bill_renewals": true, "renewal_markup": "50", "renewal_markup_max": "twenty",
	}).AssertInvalid("renewal_markup_max")
	c.ActingAs(owner).PutJSON("/settings/domains", map[string]any{
		"reminder_days": []int{30}, "bill_renewals": true, "renewal_markup": "50", "renewal_markup_max": "20",
	}).AssertRedirect("/settings/domains")

	plain, premium := domainNamed(t, c, "plain.com"), domainNamed(t, c, "premium.games")
	result := runTool(t, c, owner, "domains_set_billing", map[string]any{"domain_id": plain.ID, "cost_per_year": "10.44"})
	if !strings.Contains(result, `"yearly_price":"15.66"`) {
		t.Fatalf("a 50%% markup on 10.44 gave %s", result)
	}
	result = runTool(t, c, owner, "domains_set_billing", map[string]any{"domain_id": premium.ID, "cost_per_year": "90"})
	if !strings.Contains(result, `"yearly_price":"110.00"`) && !strings.Contains(result, `"yearly_price":"110"`) {
		t.Fatalf("the markup on a premium domain wasn't capped at 20: %s", result)
	}

	runTool(t, c, owner, "domains_set_billing", map[string]any{"domain_id": plain.ID, "bill_renewals": false, "price_per_year": "15"})
	c.AssertDatabaseHas("domains", db.Values{"id": plain.ID, "bill_renewals": false, "renewal_price": "15.00"})
	runTool(t, c, owner, "domains_set_billing", map[string]any{"domain_id": plain.ID, "price_per_year": ""})
	c.AssertDatabaseHas("domains", db.Values{"id": plain.ID, "bill_renewals": false, "renewal_price": nil})
}
