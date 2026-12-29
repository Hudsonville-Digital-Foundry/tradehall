package seeders

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"tradehall/core/models"
	"tradehall/modules/forms"
	"tradehall/modules/projects"
)

var floorPlan = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")

// seedIntake adds the bundled form templates, a project the insurance agency is discussing in
// the portal, a website questionnaire they're partway through, and a project they requested.
func seedIntake(ctx context.Context, today date.Date, agency models.Client, contact, owner, technician models.User) error {
	saved := map[string]forms.Form{}
	for _, template := range forms.Templates() {
		form := template.Form()
		if err := model.Create(ctx, &form); err != nil {
			return err
		}
		saved[template.Slug] = form
	}

	due := today.AddDays(30)
	project := projects.Project{
		ClientID:    agency.ID,
		Name:        "Second floor network refresh",
		Description: text("New access points and cabling for the second floor, where the conference room keeps dropping calls."),
		DueOn:       &due,
	}
	if err := model.Create(ctx, &project); err != nil {
		return err
	}
	for _, task := range []projects.Task{
		{Title: "Walk the second floor", Status: projects.Done, AssigneeID: &technician.ID, VisibleToClient: true},
		{Title: "Order two access points", Status: projects.Doing, AssigneeID: &owner.ID, VisibleToClient: true},
		{Title: "Pull cable to the conference room", Status: projects.Todo, AssigneeID: &technician.ID, VisibleToClient: true},
	} {
		task.ProjectID = project.ID
		if err := model.Create(ctx, &task); err != nil {
			return err
		}
	}

	posts := []struct {
		author   models.User
		body     string
		internal bool
		files    []projects.NewFile
	}{
		{contact, "Here's the floor plan for the second floor. The conference room in the back corner is the worst spot.", false,
			[]projects.NewFile{{Name: "second-floor-plan.pdf", Data: floorPlan}}},
		{owner, "Thanks Carla, that helps. Theo will walk it Tuesday at 9. Could someone let him into the conference room?", false, nil},
		{technician, "Ceiling is drop tile, so the cable run is easy. Two U7 Pros should cover it.", true, nil},
		{contact, "Tuesday works. I'll leave the conference room unlocked.", false, nil},
	}
	for _, post := range posts {
		if _, err := projects.PostComment(ctx, project, post.author, post.body, post.internal, post.files); err != nil {
			return err
		}
	}

	scopeDue := today.AddDays(7)
	website := projects.Project{ClientID: agency.ID, Name: "New agency website", Description: text("A new site with online quote requests.")}
	if err := model.Create(ctx, &website); err != nil {
		return err
	}
	request, err := forms.Send(ctx, saved["website-discovery"], forms.NewRequest{
		ClientID: agency.ID,
		Record:   &forms.Destination{Type: "project", ID: website.ID},
		DueOn:    &scopeDue,
		Message:  "Skip anything that doesn't fit an insurance agency. We'll go over the rest together.",
	}, owner)
	if err != nil {
		return err
	}
	_, _, err = forms.SaveDraft(ctx, request, contact, forms.Answers{
		"legal_business_name_if_it_s":                "Lakeshore Insurance Agency LLC",
		"phone_number_and_email_you_want_listed_pub": "616-555-0142, office@lakeshore.test",
		"your_team": []any{
			[]any{"Carla Contact", "Office manager", "Home and auto", "", "", "", "Yes"},
			[]any{"Dan Lakeshore", "Owner", "Commercial lines", "", "", "", "Yes"},
		},
	}, nil)
	if err != nil {
		return err
	}
	if _, err := forms.MakeLink(ctx, &request, forms.NewLink{For: "Dan Lakeshore"}); err != nil {
		return err
	}

	started, err := forms.Start(ctx, saved["new-project-request"], agency.ID)
	if err != nil {
		return err
	}
	_, _, err = forms.Submit(ctx, started, contact, forms.Answers{
		"project_name":                    "Security cameras for the parking lot",
		"what_do_you_need":                "We had a break-in last month. We'd like cameras covering the lot and the back door.",
		"budget":                          "$1,000 to $5,000",
		"where_is_the_work":               "Main office",
		"best_person_to_contact_about_it": "Carla",
	}, nil)

	return err
}
