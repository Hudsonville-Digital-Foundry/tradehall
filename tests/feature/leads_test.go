package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"tradehall/core/catalog"
	"tradehall/core/models"
	"tradehall/modules/leads"
	"tradehall/tests"
)

func partnerNamed(t *testing.T, c *laraveltest.Client, name string) leads.Partner {
	t.Helper()
	c.ActingAs(tests.Owner(c)).PostJSON("/referral-partners", map[string]any{
		"name": name, "company": "Kowalski Agency", "kind": "insurance", "email": "pat@kowalski.example",
	}).AssertRedirectContains("/referral-partners/")
	partner, err := model.Query[leads.Partner]().WhereEq("name", name).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return partner
}

func leadFor(t *testing.T, c *laraveltest.Client, company string, partner *leads.Partner) leads.Lead {
	t.Helper()
	form := map[string]any{"company": company, "contact_name": "Dana Whitfield", "email": "dana@lakeshore.example", "source": "website"}
	if partner != nil {
		form["partner_id"] = partner.ID
	}
	c.ActingAs(tests.Owner(c)).PostJSON("/leads", form).AssertRedirectContains("/leads/")
	lead, err := model.Query[leads.Lead]().WhereEq("company", company).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return lead
}

func TestLeadsNeedTheirPermissions(t *testing.T) {
	c := tests.New(t)

	c.Get("/leads").AssertRedirect("/login")
	c.ActingAs(tests.StaffWith(c, "clients.view")).Get("/leads").AssertForbidden()
	c.ActingAs(tests.StaffWith(c, "clients.view")).Get("/referral-partners").AssertForbidden()
	c.ActingAs(tests.StaffWith(c, "leads.leads.view")).PostJSON("/leads", map[string]any{"company": "Acme", "source": "other"}).AssertForbidden()
	c.ActingAs(tests.StaffWith(c, "leads.leads.view")).PostJSON("/referral-partners", map[string]any{"name": "Pat", "kind": "other"}).AssertForbidden()
	c.ActingAs(tests.ContactOf(c, tests.Client(c))).Get("/leads").AssertForbidden()
	c.AssertDatabaseCount("leads", 0)

	tests.Page(c.ActingAs(tests.StaffWith(c, "leads.leads.view")).Get("/leads"), "Leads/Index")
}

func TestAReferredLeadIsCountedForItsPartner(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))

	c.ActingAs(tests.Owner(c)).PostJSON("/leads", map[string]any{"company": "", "source": "nowhere"}).AssertStatus(422)
	c.AssertDatabaseCount("leads", 0)

	partner := partnerNamed(t, c, "Pat Kowalski")
	lead := leadFor(t, c, "Lakeshore Insurance Group", &partner)

	if lead.Stage != leads.NewLead || lead.Source != leads.Referral || lead.PartnerID == nil {
		t.Fatalf("the lead was saved as %+v", lead)
	}
	c.AssertDatabaseHas("lead_activities", db.Values{"lead_id": lead.ID, "kind": "created"})
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "leads.lead_created" })

	res := c.ActingAs(tests.Owner(c)).Get("/referral-partners")
	tests.Page(res, "Leads/Partners/Index")
	rows := res.Prop[[]map[string]any]("partners")
	if len(rows) != 1 || rows[0]["stats"].(map[string]any)["referred"] != float64(1) {
		t.Fatalf("the partners page showed %v", rows)
	}
	tests.Page(c.ActingAs(tests.Owner(c)).Get("/referral-partners/"+itoa(partner.ID)), "Leads/Partners/Show")
	tests.Page(c.ActingAs(tests.Owner(c)).Get("/leads/"+itoa(lead.ID)), "Leads/Show")
	c.ActingAs(tests.Owner(c)).Get("/search?q=lakesh").AssertJSONFragment(map[string]any{"kind": "Lead", "title": "Lakeshore Insurance Group"})
}

func TestMovingALeadKeepsItsHistory(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	lead := leadFor(t, c, "Lakeshore Insurance Group", nil)
	path := "/leads/" + itoa(lead.ID)

	c.ActingAs(tests.Owner(c)).From(path).PostJSON(path+"/stage", map[string]any{"stage": "checkup_booked", "note": "Booked for Thursday at 9."}).
		AssertRedirect(path)
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "checkup_booked"})
	c.AssertDatabaseHas("lead_activities", db.Values{
		"lead_id": lead.ID, "kind": "stage", "from_stage": "new", "to_stage": "checkup_booked", "body": "Booked for Thursday at 9.",
	})
	events.AssertDispatched(func(e catalog.Event) bool {
		return e.Key == "leads.lead_stage_changed" && e.Data["from"] == leads.NewLead
	})

	c.ActingAs(tests.Owner(c)).From(path).PostJSON(path+"/stage", map[string]any{"stage": "won"}).AssertRedirect(path)
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "checkup_booked"})

	c.ActingAs(tests.Owner(c)).PostJSON(path+"/stage", map[string]any{"stage": "lost", "note": "Went with their nephew."}).AssertRedirect(path)
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "lost", "lost_reason": "Went with their nephew."})
	c.ActingAs(tests.Owner(c)).PostJSON(path+"/stage", map[string]any{"stage": "new"}).AssertStatus(409)
}

func TestNotesSetTheNextFollowUp(t *testing.T) {
	c := tests.New(t)
	lead := leadFor(t, c, "Lakeshore Insurance Group", nil)
	path := "/leads/" + itoa(lead.ID)
	today := date.Today(c.Context())

	c.ActingAs(tests.Owner(c)).PostJSON(path+"/notes", map[string]any{"body": ""}).AssertStatus(422)
	c.ActingAs(tests.Owner(c)).PostJSON(path+"/notes", map[string]any{
		"body": "Renewal is in March. Call after the holidays.", "follow_up_on": today.String(), "set_follow_up": true,
	}).AssertRedirect(path)
	c.AssertDatabaseHas("lead_activities", db.Values{"lead_id": lead.ID, "kind": "note", "body": "Renewal is in March. Call after the holidays."})
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "follow_up_on": today})

	if dashboard := c.ActingAs(tests.Owner(c)).Get("/"); !strings.Contains(dashboard.Body, "Leads to follow up") ||
		!strings.Contains(dashboard.Body, "Lakeshore Insurance Group") {
		t.Fatal("the dashboard didn't list the lead due a follow-up")
	}
	if entry := navEntry(t, c.ActingAs(tests.Owner(c)).Get("/leads"), "Leads"); entry.Badge != 1 ||
		entry.TabBadges["/leads?stage=open&follow_up=due"] != 1 {
		t.Errorf("the sidebar and the Open tab count %+v, want 1 follow-up due", entry)
	}

	c.ActingAs(tests.Owner(c)).PostJSON(path+"/notes", map[string]any{"body": "Left a voicemail.", "follow_up_on": nil, "set_follow_up": true}).
		AssertRedirect(path)
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "follow_up_on": nil})
}

func TestMakingALeadAClient(t *testing.T) {
	c := tests.New(t)
	events := eventtest.New(c, eventtest.Only(catalog.Event{}))
	partner := partnerNamed(t, c, "Pat Kowalski")
	lead := leadFor(t, c, "Lakeshore Insurance Group", &partner)
	path := "/leads/" + itoa(lead.ID)

	c.ActingAs(tests.StaffWith(c, "leads.leads.manage")).PostJSON(path+"/conversion", map[string]any{}).AssertForbidden()

	res := c.ActingAs(tests.Owner(c)).PostJSON(path+"/conversion", map[string]any{})
	client, err := model.Query[models.Client]().WhereEq("name", "Lakeshore Insurance Group").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	res.AssertRedirect("/clients/" + itoa(client.ID))
	c.AssertDatabaseHas("client_contacts", db.Values{
		"client_id": client.ID, "email": "dana@lakeshore.example", "is_primary": true, "is_billing": true, "user_id": nil,
	})
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "won", "client_id": client.ID})
	c.AssertDatabaseHas("activities", db.Values{
		"client_id": client.ID, "module": "leads", "description": "Became a client from a lead, referred by Pat Kowalski (Kowalski Agency).",
	})
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "leads.lead_converted" })
	events.AssertDispatched(func(e catalog.Event) bool { return e.Key == "core.client_created" })

	c.ActingAs(tests.Owner(c)).PostJSON(path+"/conversion", map[string]any{}).AssertStatus(409)
	c.ActingAs(tests.Owner(c)).Delete(path).AssertStatus(409)

	second := leadFor(t, c, "Harbor Dental", nil)
	secondPath := "/leads/" + itoa(second.ID)
	c.ActingAs(tests.Owner(c)).From(secondPath).PostJSON(secondPath+"/conversion", map[string]any{"client_id": client.ID}).
		AssertRedirect(secondPath)
	c.AssertDatabaseHas("leads", db.Values{"id": second.ID, "stage": "new"})

	existing := tests.Client(c)
	c.ActingAs(tests.Owner(c)).PostJSON(secondPath+"/conversion", map[string]any{"client_id": existing.ID}).
		AssertRedirect("/clients/" + itoa(existing.ID))
	c.AssertDatabaseHas("leads", db.Values{"id": second.ID, "stage": "won", "client_id": existing.ID})
}

func TestLeadToolsWorkTheSameWay(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)

	partner := runTool(t, c, owner, "leads_add_partner", map[string]any{"name": "Sam Ortiz", "company": "Ortiz CPA", "kind": "accounting"})
	if !strings.Contains(partner, "Ortiz CPA") {
		t.Fatalf("leads_add_partner answered %s", partner)
	}
	saved, err := model.Query[leads.Partner]().WhereEq("name", "Sam Ortiz").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	runTool(t, c, owner, "leads_create", map[string]any{"company": "Harbor Dental", "partner_id": saved.ID, "notes": "Insurer wants MFA."})
	lead, err := model.Query[leads.Lead]().WhereEq("company", "Harbor Dental").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if lead.Source != leads.Referral {
		t.Fatalf("a lead with a partner was saved with source %q", lead.Source)
	}

	runTool(t, c, owner, "leads_move", map[string]any{"lead_id": lead.ID, "stage": "checkup_done"})
	runTool(t, c, owner, "leads_add_note", map[string]any{"lead_id": lead.ID, "body": "Sent the findings.", "follow_up_on": "2099-01-05"})
	c.AssertDatabaseHas("leads", db.Values{"id": lead.ID, "stage": "checkup_done", "follow_up_on": "2099-01-05"})

	if got := runTool(t, c, owner, "leads_get", map[string]any{"lead_id": lead.ID}); !strings.Contains(got, "Sent the findings.") {
		t.Fatalf("leads_get answered %s", got)
	}
	if got := runTool(t, c, owner, "leads_list_partners", map[string]any{}); !strings.Contains(got, `"referred":1`) {
		t.Fatalf("leads_list_partners answered %s", got)
	}

	runTool(t, c, owner, "leads_convert", map[string]any{"lead_id": lead.ID})
	c.AssertDatabaseHas("clients", db.Values{"name": "Harbor Dental"})
	if got := runTool(t, c, owner, "leads_list", map[string]any{}); strings.Contains(got, "Harbor Dental") {
		t.Fatalf("leads_list listed a won lead as open: %s", got)
	}
}
