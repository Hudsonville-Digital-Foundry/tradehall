package feature_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"tradehall/core"
	"tradehall/core/files"
	"tradehall/core/models"
	"tradehall/core/tools"
	"tradehall/modules/forms"
	"tradehall/tests"
)

func linkTokenOf(t *testing.T, c *laraveltest.Client, requestID int64) string {
	t.Helper()

	request, err := model.Find[forms.Request](c.Context(), requestID)
	if err != nil {
		t.Fatal(err)
	}
	link := forms.LinkOf(c.Context(), request)
	if link == nil {
		t.Fatalf("request %d has no link", requestID)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimPrefix(parsed.Path, "/f/")
}

func TestSomeoneFillsInAFormFromALink(t *testing.T) {
	c := tests.New(t, laraveltest.FakeDisk(files.UploadsDisk))
	mails := mailtest.New(c)
	form := scopeForm(t, c)
	client, _, project := clientProject(t, c)
	sender := tests.StaffWith(c, "forms.requests.send", "forms.requests.view")

	c.ActingAs(sender).PostJSON("/form-requests", map[string]any{
		"form_id": form.ID, "client_id": client.ID, "record": fmt.Sprintf("project:%d", project.ID),
		"delivery": "link", "link_for": "Mary Kasa",
	}).AssertRedirectContains("/form-requests/")
	request, err := model.Query[forms.Request]().WhereEq("client_id", client.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	mails.AssertQueuedTimes[forms.RequestedMail](0)
	staffPage := tests.Page(c.ActingAs(sender).Get(fmt.Sprintf("/form-requests/%d", request.ID)), "Forms/Request")
	if link := staffPage.Prop[map[string]any]("link"); link == nil || link["for"] != "Mary Kasa" {
		t.Errorf("the request page shows the link %v", link)
	}

	token := linkTokenOf(t, c, request.ID)
	page := tests.Page(c.Get("/f/"+token), "Forms/Link").AssertOK().
		AssertHeader("X-Robots-Tag", "noindex, nofollow").AssertHeader("Referrer-Policy", "no-referrer")
	if state := page.Prop[string]("state"); state != "open" {
		t.Errorf("state %q", state)
	}
	for _, question := range page.Prop[[]forms.Question]("questions") {
		if question.MapsTo != "" {
			t.Errorf("the link page says where %s goes", question.Key)
		}
	}
	c.Get("/f/" + strings.Repeat("x", 43)).AssertNotFound()

	// Drafts keep answers, so a long form can be finished later from the same link.
	c.PostJSON("/f/"+token+"/draft", map[string]any{"answers": map[string]any{"budget": "4000"}}).AssertRedirect("/f/" + token)
	c.PostJSON("/f/"+token+"/submission", map[string]any{"answers": map[string]any{}}).AssertInvalid("answers.what_are_we_building")
	c.Upload("/f/"+token+"/submission",
		url.Values{"answers[what_are_we_building]": {"A site for the shop."}, "answers[budget]": {"4000"}},
		webtest.File{Field: "files[floor_plans][]", Name: "plan.pdf", Content: pdf},
	).AssertRedirect("/f/" + token)

	submitted, _ := model.Find[forms.Request](c.Context(), request.ID)
	if submitted.Status != forms.Submitted || submitted.SubmittedBy != nil || submitted.SubmittedName == nil || *submitted.SubmittedName != "Mary Kasa" {
		t.Fatalf("request %+v", submitted)
	}
	mails.AssertQueued[forms.SubmittedMail](func(m forms.SubmittedMail, _ mail.QueuedEmail) bool { return m.Person == "Mary Kasa" })
	c.AssertDatabaseHas("activities", db.Values{"client_id": client.ID, "description": `Mary Kasa submitted the form "Project scope: Office network refresh" through a link`})
	people := tests.Page(c.ActingAs(sender).Get(fmt.Sprintf("/form-requests/%d", request.ID)), "Forms/Request").Prop[map[string]any]("people")
	if people["submitted_by"] != "Mary Kasa (through a link)" {
		t.Errorf("people %v", people)
	}

	// One time: once sent, the link only says thanks, and its files are closed.
	if state := tests.Page(c.Get("/f/"+token), "Forms/Link").Prop[string]("state"); state != "sent" {
		t.Errorf("state after sending %q", state)
	}
	c.PostJSON("/f/"+token+"/submission", map[string]any{"answers": map[string]any{"what_are_we_building": "Again"}}).AssertInvalid("form")
	upload, _ := model.Query[forms.Upload]().WhereEq("request_id", request.ID).First(c.Context())
	c.Get(fmt.Sprintf("/f/%s/files/%d", token, upload.ID)).AssertNotFound()

	// Reopening lets the same link change the answers.
	c.ActingAs(sender).Post(fmt.Sprintf("/form-requests/%d/reopening", request.ID), nil)
	c.PostJSON("/f/"+token+"/submission", map[string]any{"answers": map[string]any{"what_are_we_building": "A site and a booking page."}}).AssertRedirect("/f/" + token)

	// A new link replaces the old one, and turning it off ends it.
	c.ActingAs(sender).Post(fmt.Sprintf("/form-requests/%d/reopening", request.ID), nil)
	c.ActingAs(sender).PostJSON(fmt.Sprintf("/form-requests/%d/link", request.ID), map[string]any{"for": "Mary's manager"}).
		AssertRedirect(fmt.Sprintf("/form-requests/%d", request.ID))
	c.Get("/f/" + token).AssertNotFound()
	fresh := linkTokenOf(t, c, request.ID)
	tests.Page(c.Get("/f/"+fresh), "Forms/Link").AssertOK()
	c.ActingAs(tests.StaffWith(c, "forms.requests.view")).Delete(fmt.Sprintf("/form-requests/%d/link", request.ID)).AssertForbidden()
	c.ActingAs(sender).Delete(fmt.Sprintf("/form-requests/%d/link", request.ID)).AssertRedirect(fmt.Sprintf("/form-requests/%d", request.ID))
	c.Get("/f/" + fresh).AssertNotFound()
	c.PostJSON("/f/"+fresh+"/draft", map[string]any{}).AssertNotFound()
}

func TestAFormLinkExpires(t *testing.T) {
	c := tests.New(t, laraveltest.FakeDisk(files.UploadsDisk))
	mailtest.New(c)
	form := buildForm(t, c, map[string]any{"name": "Onboarding", "questions": []map[string]any{
		{"label": "Main contact", "type": "text"}, {"label": "Logo", "type": "file"},
	}})
	client := tests.Client(c)
	sender := tests.StaffWith(c, "forms.requests.send", "forms.requests.view")
	c.ActingAs(sender).PostJSON("/form-requests", map[string]any{"form_id": form.ID, "client_id": client.ID, "delivery": "link"})
	request, err := model.Query[forms.Request]().WhereEq("client_id", client.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	token := linkTokenOf(t, c, request.ID)
	c.Upload("/f/"+token+"/draft", url.Values{}, webtest.File{Field: "files[logo][]", Name: "logo.pdf", Content: pdf}).AssertRedirect("/f/" + token)
	upload, err := model.Query[forms.Upload]().WhereEq("request_id", request.ID).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.Get(fmt.Sprintf("/f/%s/files/%d", token, upload.ID)).AssertOK()
	if err := model.Update(c.Context(), &request, db.Values{"link_expires_at": time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}

	if state := tests.Page(c.Get("/f/"+token), "Forms/Link").Prop[string]("state"); state != "expired" {
		t.Errorf("state %q", state)
	}
	c.PostJSON("/f/"+token+"/submission", map[string]any{"answers": map[string]any{"main_contact": "Mary"}}).AssertInvalid("form")
	c.Get(fmt.Sprintf("/f/%s/files/%d", token, upload.ID)).AssertNotFound()
}

func TestAgentsMakeAndTextFormLinks(t *testing.T) {
	c := tests.New(t)
	mails := mailtest.New(c)
	form := buildForm(t, c, map[string]any{"name": "Onboarding", "questions": []map[string]any{{"label": "Main contact", "type": "text"}}})
	client := tests.Client(c)
	staff := tests.StaffWith(c, "forms.requests.send", "forms.requests.view")
	registry := core.RegistryFrom(c.Context())
	call := func(user *models.User, name string, input map[string]any) (any, error) {
		encoded, _ := json.Marshal(input)
		return registry.Call(c.Context(), user, name, tools.Invocation{Arguments: jsontext.Value(encoded)})
	}

	result, err := call(staff, "forms_send", map[string]any{"form_id": form.ID, "client_id": client.ID, "delivery": "link", "link_for": "Mary Kasa"})
	if err != nil {
		t.Fatal(err)
	}
	mails.AssertQueuedTimes[forms.RequestedMail](0)
	sent := result.(map[string]any)["request"].(forms.Request)
	link := result.(map[string]any)["link"].(*forms.Link)
	if !strings.Contains(link.URL, "/f/") || link.For == nil || *link.For != "Mary Kasa" {
		t.Errorf("link %+v", link)
	}
	if _, err := call(staff, "forms_send", map[string]any{"form_id": form.ID, "client_id": client.ID, "delivery": "fax"}); tools.KindOf(err) != tools.KindInvalidInput {
		t.Errorf("an unknown delivery: %v", err)
	}

	again, err := call(staff, "forms_create_link", map[string]any{"request_id": sent.ID, "days": 7})
	if err != nil {
		t.Fatal(err)
	}
	if renewed := again.(map[string]any)["link"].(*forms.Link); renewed.URL == link.URL || renewed.ExpiresAt.After(time.Now().AddDate(0, 0, 8)) {
		t.Errorf("renewed link %+v", renewed)
	}
	got, err := call(staff, "forms_get_request", map[string]any{"request_id": sent.ID})
	if err != nil || got.(map[string]any)["link"].(*forms.Link) == nil {
		t.Errorf("forms_get_request shows the link: %v %v", got, err)
	}

	// Texting isn't set up in tests, so the tool says so instead of failing quietly.
	if _, err := call(staff, "forms_text_link", map[string]any{"request_id": sent.ID, "phone": "nope"}); tools.KindOf(err) != tools.KindInvalidInput {
		t.Errorf("a bad number: %v", err)
	}
	if _, err := call(staff, "forms_text_link", map[string]any{"request_id": sent.ID, "phone": "616-555-0142"}); tools.KindOf(err) != tools.KindInvalidInput {
		t.Errorf("texting without Twilio: %v", err)
	}

	viewer, err := call(tests.StaffWith(c, "forms.requests.view"), "forms_get_request", map[string]any{"request_id": sent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, shown := viewer.(map[string]any)["link"]; shown {
		t.Error("staff who can only view answers shouldn't get the link, which can change them")
	}
	if _, err := call(tests.StaffWith(c, "forms.requests.view"), "forms_revoke_link", map[string]any{"request_id": sent.ID}); err == nil {
		t.Error("turning a link off needs forms.requests.send")
	}
	if _, err := call(staff, "forms_revoke_link", map[string]any{"request_id": sent.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := call(staff, "forms_text_link", map[string]any{"request_id": sent.ID, "phone": "616-555-0142"}); tools.KindOf(err) != tools.KindInvalidInput {
		t.Errorf("texting a turned-off link: %v", err)
	}
	c.AssertDatabaseHas("form_requests", db.Values{"id": sent.ID, "link_hash": nil, "link_token": nil})
}
