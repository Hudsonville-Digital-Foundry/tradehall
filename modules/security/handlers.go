package security

import (
	"fmt"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/files"
	"tradehall/core/lists"
	"tradehall/core/models"
)

func index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewReports); err != nil {
		return web.Fail(err)
	}
	names, err := products(r)
	if err != nil {
		return web.Fail(err)
	}
	productOptions := []lists.Option{}
	for _, name := range names {
		productOptions = append(productOptions, lists.Option{Value: name, Label: name})
	}
	statusOptions := []lists.Option{{Value: "open", Label: "Open"}}
	for _, status := range statuses {
		statusOptions = append(statusOptions, lists.Option{Value: string(status), Label: status.Label()})
	}
	statusOptions = append(statusOptions, lists.Option{Value: "", Label: "All"})

	reports, list, err := lists.Get(r, model.Query[Report](), lists.Spec[Report]{
		SearchPlaceholder: "Find a report or reporter",
		Search: func(q *model.Builder[Report], pattern string) *model.Builder[Report] {
			return q.WhereLike("title", pattern, false).OrWhereLike("reporter_name", pattern, false).
				OrWhereLike("reporter_email", pattern, false).OrWhereLike("product", pattern, false)
		},
		Sorts: map[string]string{
			"title": "lower(title)", "product": "lower(product)", "created": "created_at",
			"severity": "case severity when 'critical' then 4 when 'high' then 3 when 'medium' then 2 when 'low' then 1 else 0 end",
		},
		Sort: "created", Direction: "desc", Tiebreak: "id",
		Filters: []lists.Filter[Report]{
			{
				Key: "status", Label: "Status", Default: "open", Tabs: true, Options: statusOptions,
				Apply: func(q *model.Builder[Report], value string) *model.Builder[Report] {
					if value == "open" {
						return q.WhereIn("status", openStatuses)
					}

					return q.WhereEq("status", value)
				},
			},
			lists.Is[Report]("product", "Product", "product", productOptions...),
			lists.Is[Report]("severity", "Severity", "severity", lists.Options(string(Critical), string(High), string(Medium), string(Low))...),
		},
	})
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Security/Index", inertia.Props{"reports": reports, "list": list})
}

func show(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, viewReports); err != nil {
		return web.Fail(err)
	}
	report, err := model.FromRoute[Report](r, "report")
	if err != nil {
		return web.Fail(err)
	}
	history, err := History(r, report)
	if err != nil {
		return web.Fail(err)
	}
	names, err := products(r)
	if err != nil {
		return web.Fail(err)
	}
	canManage, err := user.Can(r, manageReports)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Security/Show", inertia.Props{
		"report": report, "history": history, "products": names, "can_manage": canManage,
	})
}

type ReportForm struct {
	Title       string   `json:"title"`
	Product     string   `json:"product"`
	Status      Status   `json:"status"`
	Severity    Severity `json:"severity"`
	AdvisoryURL string   `json:"advisory_url"`
}

func (f *ReportForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Max(300)),
		rule.Field(&f.Product, rule.Max(100)),
		rule.Field(&f.Status, rule.Required, rule.In(statuses...)),
		rule.Field(&f.Severity, rule.In(severities...)),
		rule.Field(&f.AdvisoryURL, rule.Max(500), rule.When(f.AdvisoryURL != "", rule.URL, rule.StartsWith("https://"))),
	)
}

func update(r *web.Request) *web.Response {
	report, user, err := managed(r)
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[ReportForm]()
	if err != nil {
		return web.Fail(err)
	}
	if err := Update(r, &report, Details{
		Title: strings.TrimSpace(input.Title), Product: strings.TrimSpace(input.Product),
		Status: input.Status, Severity: input.Severity, AdvisoryURL: input.AdvisoryURL,
	}, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Report saved.")

	return web.Redirect(reportPath(report.ID))
}

func destroy(r *web.Request) *web.Response {
	report, _, err := managed(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := Delete(r, &report); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Report #%d deleted.", report.ID))

	return web.Redirect("/security/reports")
}

type NoteForm struct {
	Body string `json:"body"`
}

func (f *NoteForm) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Body, rule.Required, rule.Max(20_000)))
}

// storeNote handles POST /security/reports/{report}/notes.
func storeNote(r *web.Request) *web.Response {
	report, user, err := managed(r)
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[NoteForm]()
	if err != nil {
		return web.Fail(err)
	}
	if _, err := AddNote(r, &report, input.Body, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Note added.")

	return web.Redirect(reportPath(report.ID))
}

func managed(r *web.Request) (Report, *models.User, error) {
	user := models.CurrentUser(r)
	for _, permission := range []string{viewReports, manageReports} {
		if err := access.Authorize(r, user, permission); err != nil {
			return Report{}, nil, err
		}
	}
	report, err := model.FromRoute[Report](r, "report")

	return report, user, err
}

// showAttachment only ever downloads, with nosniff and a sandbox policy, and there is no preview:
// the file is whatever a stranger sent.
func showAttachment(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), viewReports); err != nil {
		return web.Fail(err)
	}
	report, err := model.FromRoute[Report](r, "report")
	if err != nil {
		return web.Fail(err)
	}
	attachment, err := model.Query[Attachment]().WhereEq("report_id", report.ID).WhereEq("id", r.PathValue("attachment")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	disk, err := files.Uploads(r)
	if err != nil {
		return web.Fail(err)
	}

	return disk.Download(r, attachment.Path, attachment.Name)
}
