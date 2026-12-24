package feature_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"tradehall/core"
	"tradehall/core/tools"
	"tradehall/modules/forms"
	"tradehall/modules/leads"
	"tradehall/tests"
)

func inquiryQuestions() []map[string]any {
	return []map[string]any{
		{"label": "Business name", "type": "text", "required": true, "maps_to": "lead.company"},
		{"label": "Your name", "type": "text", "required": true, "maps_to": "lead.contact_name"},
		{"label": "Email", "type": "email", "required": true, "maps_to": "lead.email"},
		{"label": "Phone", "type": "text", "maps_to": "lead.phone"},
		{"label": "Where do you sell?", "type": "multi_select", "options": []string{"In a shop", "Online", "At events"}},
	}
}

func publicInquiryForm(t *testing.T, c *laraveltest.Client) forms.Form {
	t.Helper()

	return buildForm(t, c, map[string]any{
		"name": "Start a project", "public_slug": "Start a project", "notify_email": "owner@foundry.test", "questions": inquiryQuestions(),
	})
}

func inquiryAnswers(email string) map[string]any {
	return map[string]any{"answers": map[string]any{
		"business_name": "Lakeshore Books", "your_name": "Dana Whitfield", "email": email, "phone": "616-555-0142",
		"where_do_you_sell": []string{"In a shop", "Online"},
	}}
}

func TestAPublicFormFilesALead(t *testing.T) {
	c := tests.New(t)
	mails := mailtest.New(c)
	publicInquiryForm(t, c)

	page := tests.Page(c.Get("/inquire/start-a-project"), "Forms/Public").AssertOK()
	for _, question := range page.Prop[[]forms.Question]("questions") {
		if question.MapsTo != "" {
			t.Errorf("the public page says where %s goes", question.Key)
		}
	}
	c.PostJSON("/inquire/start-a-project", map[string]any{"answers": map[string]any{"email": "nope"}}).
		AssertInvalid("answers.business_name", "answers.your_name", "answers.email")

	c.PostJSON("/inquire/start-a-project", inquiryAnswers("Dana@Lakeshore.test")).AssertRedirect("/inquire/start-a-project?sent=1")
	lead, err := model.Query[leads.Lead]().OrderByDesc("id").First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	if lead.Company != "Lakeshore Books" || *lead.ContactName != "Dana Whitfield" || *lead.Email != "dana@lakeshore.test" ||
		*lead.Phone != "616-555-0142" || lead.Source != leads.Website || lead.Stage != leads.NewLead {
		t.Errorf("lead %+v", lead)
	}
	if !strings.Contains(*lead.Notes, "**Where do you sell?**\nIn a shop, Online") {
		t.Errorf("notes %q", *lead.Notes)
	}
	mails.AssertQueued(func(m forms.InquiryMail, sent mail.QueuedEmail) bool {
		return sent.HasTo("owner@foundry.test") && m.From == "Lakeshore Books" && slices.Contains(m.Answers, forms.InquiryAnswer{Question: "Where do you sell?", Answer: "In a shop, Online"})
	})

	c.PostJSON("/inquire/start-a-project", inquiryAnswers("dana@lakeshore.test")).AssertRedirect("/inquire/start-a-project?sent=1")
	if count, _ := model.Query[leads.Lead]().Count(c.Context()); count != 1 {
		t.Errorf("a second inquiry made %d leads, want a note on the first", count)
	}
	history, err := leads.History(c.Context(), lead)
	if err != nil || len(history) != 2 || !strings.Contains(history[0].Body, "Start a project") {
		t.Errorf("history %+v, %v", history, err)
	}
}

func TestPublicFormsKeepSpamOut(t *testing.T) {
	c := tests.New(t)
	publicInquiryForm(t, c)

	bot := inquiryAnswers("bot@spam.test")
	bot["fax_number"] = "555"
	c.PostJSON("/inquire/start-a-project", bot).AssertRedirect("/inquire/start-a-project?sent=1")
	if count, _ := model.Query[leads.Lead]().Count(c.Context()); count != 0 {
		t.Errorf("a bot made %d leads", count)
	}

	for i := range 5 {
		c.PostJSON("/inquire/start-a-project", inquiryAnswers(fmt.Sprintf("shop%d@example.test", i))).AssertRedirect("/inquire/start-a-project?sent=1")
	}
	c.PostJSON("/inquire/start-a-project", inquiryAnswers("shop6@example.test")).AssertInvalid("form")
	if count, _ := model.Query[leads.Lead]().Count(c.Context()); count != 5 {
		t.Errorf("%d leads after six forms from one address, want 5", count)
	}
}

func TestOnlyPublicFormsHaveAPage(t *testing.T) {
	c := tests.New(t)
	form := publicInquiryForm(t, c)
	owner := tests.Owner(c)

	refused := func(field string, change map[string]any) {
		t.Helper()
		values := map[string]any{"name": "Another", "public_slug": "another", "questions": inquiryQuestions()}
		for key, value := range change {
			values[key] = value
		}
		c.ActingAs(owner).PostJSON("/forms", values).AssertInvalid(field)
	}
	refused("public_slug", map[string]any{"public_slug": "start-a-project"})
	refused("public_slug", map[string]any{"questions": inquiryQuestions()[:2]})
	refused("public_slug", map[string]any{"questions": append(inquiryQuestions(), map[string]any{"label": "Logo", "type": "file"})})
	refused("notify_email", map[string]any{"notify_email": "not an email"})

	c.ActingAs(owner).Delete(fmt.Sprintf("/forms/%d", form.ID)).AssertRedirect("/forms")
	c.Get("/inquire/start-a-project").AssertNotFound()
	c.PostJSON("/inquire/start-a-project", inquiryAnswers("dana@lakeshore.test")).AssertNotFound()
}

func TestAgentsBuildForms(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	call := func(name string, input map[string]any) (map[string]any, error) {
		t.Helper()
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		result, err := core.RegistryFrom(c.Context()).Call(c.Context(), owner, name, tools.Invocation{Arguments: jsontext.Value(encoded)})
		if err != nil {
			return nil, err
		}

		return result.(map[string]any), nil
	}

	if _, err := call("forms_create", map[string]any{"name": "Bad", "public_slug": "bad", "questions": inquiryQuestions()[:1]}); err == nil {
		t.Error("a public form with no email question was saved")
	}
	created, err := call("forms_create", map[string]any{"name": "Start a project", "questions": inquiryQuestions()})
	if err != nil {
		t.Fatal(err)
	}
	form := created["form"].(forms.Form)
	c.Get("/inquire/start-a-project").AssertNotFound()

	updated, err := call("forms_update", map[string]any{"form_id": form.ID, "public_slug": "start-a-project"})
	if err != nil {
		t.Fatal(err)
	}
	if url, _ := updated["public_url"].(string); !strings.HasSuffix(url, "/inquire/start-a-project") {
		t.Errorf("public_url %q", url)
	}
	saved, _ := model.Find[forms.Form](c.Context(), form.ID)
	if len(saved.Questions.V) != 5 || saved.Name != "Start a project" {
		t.Errorf("saved %+v", saved)
	}
	c.Get("/inquire/start-a-project").AssertOK()
}
