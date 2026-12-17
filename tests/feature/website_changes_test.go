package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	lmail "go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/numeric"

	"tradehall/modules/agreements"
	"tradehall/modules/invoicing"
	"tradehall/modules/websites"
	"tradehall/tests"
)

func changeOf(t *testing.T, c *laraveltest.Client, id int64) websites.ChangeRequest {
	t.Helper()
	change, err := model.Find[websites.ChangeRequest](c.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	return change
}

func latestChange(t *testing.T, c *laraveltest.Client) websites.ChangeRequest {
	t.Helper()
	change, err := model.Query[websites.ChangeRequest]().OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}

	return change
}

func changeURL(change websites.ChangeRequest, step string) string {
	path := "/website-changes/" + itoa(change.ID)
	if step != "" {
		path += "/" + step
	}

	return path
}

func portalChangeURL(change websites.ChangeRequest, step string) string {
	return "/portal" + changeURL(change, step)
}

func TestClientsAskForWebsiteChangesInThePortal(t *testing.T) {
	c := tests.New(t)
	mail := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	website := addWebsite(t, c, owner, client, map[string]any{"name": "Coffee shop", "monitored": false})

	tests.Page(c.ActingAs(contact).Get("/portal/website-changes"), "Websites/Changes/Portal").AssertProp("websites.0.id", float64(website.ID))
	c.ActingAs(contact).PostJSON("/portal/website-changes", map[string]any{"website_id": website.ID, "title": ""}).AssertInvalid("title", "details")
	c.ActingAs(contact).PostJSON("/portal/website-changes", map[string]any{
		"website_id": website.ID, "title": "Holiday hours banner", "details": "Closed **Dec 24 to 26**.",
	}).AssertRedirectContains("/portal/website-changes/")

	change := latestChange(t, c)
	if change.Status != websites.Requested || change.ClientID != client.ID || change.RequestedBy == nil || *change.RequestedBy != contact.ID {
		t.Fatalf("change = %+v", change)
	}
	c.AssertDatabaseHas("website_change_entries", db.Values{"change_id": change.ID, "kind": "requested", "user_id": contact.ID})
	c.AssertDatabaseHas("activities", db.Values{"client_id": client.ID, "module": "websites", "visible_to_client": true})
	mail.AssertQueued(func(m websites.ChangeMail, queued lmail.QueuedEmail) bool {
		return m.Subject == "Website change request: Holiday hours banner" && strings.HasSuffix(m.URL, changeURL(change, ""))
	})

	tests.Page(c.ActingAs(contact).Get(portalChangeURL(change, "")), "Websites/Changes/PortalShow").
		AssertProp("change.title", "Holiday hours banner").AssertProp("change.client_may_cancel", true)
	tests.Page(c.ActingAs(owner).Get("/website-changes"), "Websites/Changes/Index").AssertProp("changes.0.id", float64(change.ID))
	if entry := navEntry(t, c.ActingAs(owner).Get("/website-changes"), "Website changes"); entry.Badge != 1 ||
		entry.TabBadges["/website-changes?status=open"] != 1 {
		t.Errorf("the sidebar and the Open tab count %+v, want 1", entry)
	}
	tests.Page(c.ActingAs(owner).Get(changeURL(change, "")), "Websites/Changes/Show")

	other := tests.Client(c)
	stranger := tests.ContactOf(c, other)
	c.ActingAs(stranger).Get(portalChangeURL(change, "")).AssertNotFound()
	c.ActingAs(stranger).PostJSON(portalChangeURL(change, "comments"), map[string]any{"body": "Hi"}).AssertNotFound()
	c.ActingAs(stranger).PostJSON("/portal/website-changes", map[string]any{
		"website_id": website.ID, "title": "Sneaky", "details": "Not mine",
	}).AssertInvalid("website_id")
	c.ActingAs(contact).Get("/website-changes").AssertForbidden()
	c.ActingAs(tests.StaffWith(c, websites.ViewPermission)).PostJSON(changeURL(change, "hours"), map[string]any{}).AssertForbidden()
}

func TestASmallChangeUsesPlanHoursAndGoesLiveOnlyAfterSignOff(t *testing.T) {
	c := tests.New(t)
	mail := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	website := addWebsite(t, c, owner, client, map[string]any{"monitored": false})
	_, err := agreements.Start(c.Context(), client.ID, agreements.Terms{
		Name: "Website care", Pricing: agreements.Flat, Price: numeric.MustParse("99"), Quantity: 1,
		IncludedHours: numeric.MustParse("2"), StartsOn: date.Today(c.Context()).AddDays(10),
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	change, err := websites.RequestChange(c.Context(), website, "New staff photo", "Swap in the new team photo.", contact)
	if err != nil {
		t.Fatal(err)
	}

	tests.Page(c.ActingAs(owner).Get(changeURL(change, "")), "Websites/Changes/Show").
		AssertProp("plans.0.name", "Website care").AssertProp("plans.0.left_hours", "2.00")
	c.ActingAs(owner).From(changeURL(change, "")).PostJSON(changeURL(change, "preview"), map[string]any{"preview_url": "https://preview.example"}).
		AssertRedirectBackWithErrors("preview_url")
	c.ActingAs(owner).PostJSON(changeURL(change, "hours"), map[string]any{"estimate_hours": "1.5", "note": "About an hour and a half."}).
		AssertRedirect(changeURL(change, ""))
	change = changeOf(t, c, change.ID)
	if change.Status != websites.InProgress || change.Billing == nil || *change.Billing != websites.ByHours {
		t.Fatalf("change = %+v", change)
	}

	c.ActingAs(owner).PostJSON(changeURL(change, "time"), map[string]any{
		"worked_on": date.Today(c.Context()).String(), "hours": "1.5", "description": "Cropped and swapped the photo",
	}).AssertRedirect(changeURL(change, ""))
	c.AssertDatabaseHas("time_entries", db.Values{"client_id": client.ID, "description": "Website change #" + itoa(change.ID) + ": Cropped and swapped the photo"})
	c.AssertDatabaseHas("billable_items", db.Values{"client_id": client.ID, "source": "timesheets"})
	tests.Page(c.ActingAs(owner).Get(changeURL(change, "")), "Websites/Changes/Show").
		AssertProp("change.hours_logged", "1.50").AssertProp("plans.0.left_hours", "0.50")

	c.ActingAs(owner).From(changeURL(change, "")).PostJSON(changeURL(change, "live"), map[string]any{}).AssertRedirectBackWithErrors("live")
	c.ActingAs(owner).PostJSON(changeURL(change, "preview"), map[string]any{"preview_url": "preview.example/team", "note": "Have a look."}).
		AssertRedirect(changeURL(change, ""))
	mail.AssertQueued(func(m websites.ChangeMail, _ lmail.QueuedEmail) bool {
		return m.Subject == "Ready for your review: New staff photo" && strings.HasSuffix(m.URL, portalChangeURL(change, ""))
	})
	change = changeOf(t, c, change.ID)
	if change.Status != websites.InReview || change.PreviewURL == nil || *change.PreviewURL != "https://preview.example/team" {
		t.Fatalf("change = %+v", change)
	}
	tests.Page(c.ActingAs(contact).Get(portalChangeURL(change, "")), "Websites/Changes/PortalShow").
		AssertProp("change.preview_url", "https://preview.example/team").AssertProp("change.client_may_cancel", false)
	c.ActingAs(contact).From(portalChangeURL(change, "")).PostJSON(portalChangeURL(change, "cancel"), map[string]any{}).AssertRedirectBackWithErrors("cancel")

	c.ActingAs(contact).PostJSON(portalChangeURL(change, "revisions"), map[string]any{"body": "Brighter, please."}).
		AssertRedirect(portalChangeURL(change, ""))
	if changeOf(t, c, change.ID).Status != websites.InProgress {
		t.Fatal("revisions should send the change back to in progress")
	}
	c.ActingAs(owner).PostJSON(changeURL(change, "preview"), map[string]any{"preview_url": "https://preview.example/team2"})
	c.ActingAs(contact).PostJSON(portalChangeURL(change, "approve"), map[string]any{"note": "Looks great"}).AssertRedirect(portalChangeURL(change, ""))
	change = changeOf(t, c, change.ID)
	if change.Status != websites.Approved || change.ApprovedBy == nil || *change.ApprovedBy != contact.ID {
		t.Fatalf("change = %+v", change)
	}
	mail.AssertQueued(func(m websites.ChangeMail, _ lmail.QueuedEmail) bool { return m.Subject == "Approved: New staff photo" })

	c.ActingAs(owner).PostJSON(changeURL(change, "live"), map[string]any{"note": "Published."}).AssertRedirect(changeURL(change, ""))
	change = changeOf(t, c, change.ID)
	if change.Status != websites.Live || change.LiveAt == nil {
		t.Fatalf("change = %+v", change)
	}
	mail.AssertQueued(func(m websites.ChangeMail, _ lmail.QueuedEmail) bool { return m.Subject == "Live: New staff photo" })
	c.AssertDatabaseCount("website_change_entries", 8)
}

func TestABiggerChangeIsQuotedAndStartsWhenTheClientAccepts(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	website := addWebsite(t, c, owner, client, map[string]any{"monitored": false})
	change, err := websites.RequestChange(c.Context(), website, "Online ordering", "Add ordering with pickup times.", contact)
	if err != nil {
		t.Fatal(err)
	}

	c.ActingAs(tests.StaffWith(c, websites.ViewPermission, websites.ChangesPermission)).PostJSON(changeURL(change, "quote"), map[string]any{
		"expires_on": date.Today(c.Context()).AddDays(14).String(), "due_days": 14,
		"lines": []map[string]any{{"description": "Online ordering", "quantity": "12", "unit_price": "125"}},
	}).AssertForbidden()
	c.ActingAs(owner).PostJSON(changeURL(change, "quote"), map[string]any{
		"expires_on": date.Today(c.Context()).AddDays(14).String(), "due_days": 14,
		"lines": []map[string]any{{"description": "Online ordering", "quantity": "12", "unit_price": "125"}},
	}).AssertRedirect(changeURL(change, ""))
	change = changeOf(t, c, change.ID)
	if change.Status != websites.Quoted || change.QuoteID == nil {
		t.Fatalf("change = %+v", change)
	}
	c.AssertDatabaseHas("quotes", db.Values{"id": *change.QuoteID, "client_id": client.ID, "total": "1500.00"})
	c.ActingAs(owner).From(changeURL(change, "")).PostJSON(changeURL(change, "time"), map[string]any{"worked_on": date.Today(c.Context()).String(), "hours": "1"}).
		AssertRedirectBackWithErrors("hours")

	c.ActingAs(contact).Post("/portal/quotes/"+itoa(*change.QuoteID)+"/accept", nil)
	change = changeOf(t, c, change.ID)
	if change.Status != websites.InProgress {
		t.Fatalf("accepting the quote should start the change, got %s", change.Status)
	}
	c.AssertDatabaseHas("website_change_entries", db.Values{"change_id": change.ID, "kind": "quote_accepted", "user_id": contact.ID})

	c.ActingAs(owner).PostJSON(changeURL(change, "time"), map[string]any{"worked_on": date.Today(c.Context()).String(), "hours": "3"}).
		AssertRedirect(changeURL(change, ""))
	c.AssertDatabaseCount("time_entries", 0)
	c.AssertDatabaseHas("website_change_entries", db.Values{"change_id": change.ID, "kind": "time", "internal": true})

	declined, err := websites.RequestChange(c.Context(), website, "New logo", "Refresh the logo.", contact)
	if err != nil {
		t.Fatal(err)
	}
	declined, quote, err := websites.QuoteChange(c.Context(), declined, websites.QuoteDraft{
		ExpiresOn: date.Today(c.Context()).AddDays(30), DueDays: 30,
		Lines: []invoicing.Line{{Description: "Logo", Quantity: numeric.FromInt(1), UnitPrice: numeric.MustParse("400")}},
	}, owner)
	if err != nil {
		t.Fatal(err)
	}
	c.ActingAs(contact).Post("/portal/quotes/"+itoa(quote.ID)+"/decline", nil)
	if changeOf(t, c, declined.ID).Status != websites.QuoteDeclined {
		t.Fatal("declining the quote should mark the change declined")
	}
	c.ActingAs(owner).PostJSON(changeURL(declined, "hours"), map[string]any{}).AssertRedirect(changeURL(declined, ""))
	if changeOf(t, c, declined.ID).Status != websites.InProgress {
		t.Fatal("staff can still take a declined change on with plan hours")
	}
}

func TestInternalCommentsStayWithStaff(t *testing.T) {
	c := tests.New(t)
	mail := mailtest.New(c)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	website := addWebsite(t, c, owner, client, map[string]any{"monitored": false})
	change, err := websites.RequestChange(c.Context(), website, "Fix typo", "Footer says 2025.", contact)
	if err != nil {
		t.Fatal(err)
	}

	c.ActingAs(owner).PostJSON(changeURL(change, "comments"), map[string]any{"body": "Ask Sam, he built the footer.", "internal": true})
	c.ActingAs(owner).PostJSON(changeURL(change, "comments"), map[string]any{"body": "On it today."})
	c.ActingAs(contact).PostJSON(portalChangeURL(change, "comments"), map[string]any{"body": "Thanks!", "internal": true})

	mail.AssertQueuedTimes[websites.ChangeMail](3)
	mail.AssertQueued(func(m websites.ChangeMail, _ lmail.QueuedEmail) bool {
		return m.Subject == "New comment on your website change"
	})
	mail.AssertQueued(func(m websites.ChangeMail, _ lmail.QueuedEmail) bool { return m.Subject == "New comment on Fix typo" })
	c.AssertDatabaseHas("website_change_entries", db.Values{"change_id": change.ID, "body": "Thanks!", "internal": false})
	tests.Page(c.ActingAs(contact).Get(portalChangeURL(change, "")), "Websites/Changes/PortalShow").
		AssertPropMissing("history.3")
	tests.Page(c.ActingAs(owner).Get(changeURL(change, "")), "Websites/Changes/Show").AssertProp("history.1.internal", true)

	c.ActingAs(contact).PostJSON(portalChangeURL(change, "cancel"), map[string]any{"note": "Fixed it myself"}).AssertRedirect(portalChangeURL(change, ""))
	if changeOf(t, c, change.ID).Status != websites.Cancelled {
		t.Fatal("a contact can call off a change before work starts")
	}
}

func TestWebsiteChangeToolsRunTheWholeFlow(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	client := tests.Client(c)
	contact := tests.ContactOf(c, client)
	website := addWebsite(t, c, owner, client, map[string]any{"monitored": false})

	created := runTool(t, c, owner, "websites_request_change", map[string]any{
		"website_id": website.ID, "title": "Menu update", "details": "New fall menu PDF.",
	})
	if !strings.Contains(created, `"status":"requested"`) {
		t.Fatalf("created = %s", created)
	}
	change := latestChange(t, c)
	runTool(t, c, owner, "websites_plan_change", map[string]any{"change_id": change.ID, "estimate_hours": 1})
	runTool(t, c, owner, "websites_log_change_time", map[string]any{"change_id": change.ID, "hours": "0.5", "description": "Uploaded the menu"})
	if _, err := callTool(c, owner, "websites_publish_change", map[string]any{"change_id": change.ID}); err == nil ||
		!strings.Contains(err.Error(), "only after the client approves") {
		t.Fatalf("publishing before approval: %v", err)
	}
	runTool(t, c, owner, "websites_share_preview", map[string]any{"change_id": change.ID, "preview_url": "https://staging.example/menu"})
	runTool(t, c, owner, "websites_comment_change", map[string]any{"change_id": change.ID, "body": "Check the prices", "internal": true})
	if _, err := websites.ApproveChange(c.Context(), changeOf(t, c, change.ID), nil, contact); err != nil {
		t.Fatal(err)
	}
	runTool(t, c, owner, "websites_publish_change", map[string]any{"change_id": change.ID})
	got := runTool(t, c, owner, "websites_get_change", map[string]any{"change_id": change.ID})
	for _, want := range []string{`"status":"live"`, `"kind":"approved"`, `"kind":"time"`, `"internal":true`} {
		if !strings.Contains(got, want) {
			t.Fatalf("websites_get_change missing %s: %s", want, got)
		}
	}
	if listed := runTool(t, c, owner, "websites_list_changes", map[string]any{}); strings.Contains(listed, `"Menu update"`) {
		t.Fatalf("live changes aren't open: %s", listed)
	}
	if listed := runTool(t, c, owner, "websites_list_changes", map[string]any{"status": "all"}); !strings.Contains(listed, `"Menu update"`) {
		t.Fatalf("status all should list it: %s", listed)
	}

	quoted, err := websites.RequestChange(c.Context(), website, "Gift cards", "Sell gift cards.", contact)
	if err != nil {
		t.Fatal(err)
	}
	runTool(t, c, owner, "websites_quote_change", map[string]any{
		"change_id": quoted.ID, "lines": []map[string]any{{"description": "Gift cards", "quantity": 1, "unit_price": "600"}},
	})
	runTool(t, c, owner, "websites_cancel_change", map[string]any{"change_id": quoted.ID, "reason": "Going with Square"})
	quote, err := model.Find[invoicing.Quote](c.Context(), *changeOf(t, c, quoted.ID).QuoteID)
	if err != nil || quote.Status != invoicing.Withdrawn {
		t.Fatalf("cancelling should withdraw the open quote: %+v %v", quote, err)
	}

	tech := limitedToAssigned(t, c, owner, websites.ViewPermission, websites.ChangesPermission)
	assign(c, owner, tests.Client(c), tech)
	if _, err := callTool(c, tech, "websites_get_change", map[string]any{"change_id": change.ID}); err == nil {
		t.Fatal("a tech limited to another client shouldn't see the change")
	}
	if listed := runTool(t, c, tech, "websites_list_changes", map[string]any{"status": "all"}); strings.Contains(listed, "Menu update") {
		t.Fatalf("a tech limited to another client shouldn't list the change: %s", listed)
	}
}
