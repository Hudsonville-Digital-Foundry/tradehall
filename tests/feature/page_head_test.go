package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"tradehall/core/branding"
	"tradehall/tests"
)

func nameTheBusiness(t *testing.T, c *laraveltest.Client, name string) {
	t.Helper()
	if err := branding.Save(c.Context(), branding.Profile{Name: name}); err != nil {
		t.Fatal(err)
	}
}

func TestPagesNameTheBusinessForLinkPreviews(t *testing.T) {
	c := tests.New(t)
	nameTheBusiness(t, c, "Lakeshore IT")
	owner := tests.Owner(c)

	c.Get("/login").AssertOK().
		AssertTitle("Log in · Lakeshore IT").
		AssertMeta("description", "Log in to Lakeshore IT.").
		AssertMeta("og:site_name", "Lakeshore IT").
		AssertMeta("og:title", "Log in · Lakeshore IT").
		AssertMetaMissing("robots")

	c.ActingAs(owner).Get("/clients").AssertOK().
		AssertTitle("Lakeshore IT").
		AssertMeta("og:site_name", "Lakeshore IT")
}

func TestPagesWithoutABusinessNameUseTheAppName(t *testing.T) {
	c := tests.New(t)
	tests.Owner(c)

	c.Get("/login").AssertOK().AssertTitle("Log in · Tradehall").AssertMeta("og:site_name", "Tradehall")
}

func TestAPublicFormPreviewsWithItsNameAndIntro(t *testing.T) {
	c := tests.New(t)
	nameTheBusiness(t, c, "Lakeshore IT")
	buildForm(t, c, map[string]any{
		"name": "Start a project", "public_slug": "start-a-project", "questions": inquiryQuestions(),
		"description": "Tell us about your **business**.\n\nWe answer within a day.",
	})

	c.Get("/inquire/start-a-project").AssertOK().
		AssertTitle("Start a project · Lakeshore IT").
		AssertMeta("description", "Tell us about your business. We answer within a day.").
		AssertMeta("og:title", "Start a project · Lakeshore IT").
		AssertMetaMissing("robots")
}

func TestPrivateLinksStayOutOfSearchResults(t *testing.T) {
	c := tests.New(t)
	nameTheBusiness(t, c, "Lakeshore IT")
	openBooking(t, c, nil)
	bookCheckup(c, firstSlot, "dana@lakeshore.example")
	appointment := appointmentFor(t, c, "dana@lakeshore.example")

	c.Get("/book/tech-checkup").AssertOK().AssertTitle("Book a Tech Checkup · Lakeshore IT").AssertMetaMissing("robots")
	c.Get("/book/manage/"+appointment.Token).AssertOK().AssertMeta("robots", "noindex, nofollow")
	c.Get("/reset-password/some-token?email=dana@lakeshore.example").AssertOK().AssertMeta("robots", "noindex, nofollow")
	c.Get("/invitations/some-token").AssertMeta("robots", "noindex, nofollow")
	c.Get("/no-such-page").AssertNotFound().AssertMeta("robots", "noindex, nofollow")
}
