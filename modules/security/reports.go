package security

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"tradehall/core/audit"
	"tradehall/core/files"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

func reportPath(id int64) string {
	return fmt.Sprintf("/security/reports/%d", id)
}

// Details are the parts of a report staff fill in while working it.
type Details struct {
	Title       string
	Product     string
	Status      Status
	Severity    Severity
	AdvisoryURL string
}

func (r Report) details() Details {
	return Details{Title: r.Title, Product: r.Product, Status: r.Status, Severity: r.Severity, AdvisoryURL: r.AdvisoryURL}
}

// Update changes a report's details and notes what changed on its history. The audit log gets the
// report's number and status only: people who read the log may not see reports.
func Update(ctx context.Context, report *Report, details Details, by *models.User) error {
	before := report.details()
	changes := []string{}
	change := func(name, from, to string) {
		if from == to {
			return
		}
		if to == "" {
			to = "not set"
		}
		changes = append(changes, name+" changed to "+to+".")
	}
	change("Title", before.Title, details.Title)
	change("Product", before.Product, details.Product)
	change("Status", before.Status.Label(), details.Status.Label())
	change("Severity", before.Severity.Label(), details.Severity.Label())
	change("Advisory", before.AdvisoryURL, details.AdvisoryURL)
	if len(changes) == 0 {
		return nil
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, report, db.Values{
			"title": details.Title, "product": details.Product, "status": details.Status,
			"severity": details.Severity, "advisory_url": details.AdvisoryURL,
		}); err != nil {
			return err
		}
		if err := model.Create(ctx, &Entry{ReportID: report.ID, UserID: &by.ID, Kind: kindChange, Body: strings.Join(changes, " ")}); err != nil {
			return err
		}

		return record(ctx, "updated", fmt.Sprintf("Updated security report #%d, now %s", report.ID, strings.ToLower(report.Status.Label())), *report)
	})
}

// AddNote puts a staff note on a report. The reporter never sees it.
func AddNote(ctx context.Context, report *Report, body string, by *models.User) (Entry, error) {
	note := Entry{ReportID: report.ID, UserID: &by.ID, Kind: kindNote, Body: body}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &note); err != nil {
			return err
		}
		if err := model.Update(ctx, report, db.Values{"updated_at": date.Now(ctx)}); err != nil {
			return err
		}

		return record(ctx, "noted", fmt.Sprintf("Added a note to security report #%d", report.ID), *report)
	})

	return note, err
}

// Delete removes a report, its history, and its files for good.
func Delete(ctx context.Context, report *Report) error {
	attachments, err := model.Query[Attachment]().WhereEq("report_id", report.ID).Get(ctx)
	if err != nil {
		return err
	}
	disk, err := files.Uploads(ctx)
	if err != nil {
		return err
	}
	for _, attachment := range attachments {
		if err := disk.Delete(ctx, attachment.Path); err != nil {
			return err
		}
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := record(ctx, "deleted", fmt.Sprintf("Deleted security report #%d", report.ID), *report); err != nil {
			return err
		}

		return model.Delete(ctx, report)
	})
}

func record(ctx context.Context, verb, summary string, report Report) error {
	return audit.Record(ctx, audit.Change{
		Action: "security_report." + verb, Summary: summary, Subject: "security_report", SubjectID: report.ID,
	})
}

// History is everything on a report, oldest first, with each email's files.
func History(ctx context.Context, report Report) ([]Entry, error) {
	entries, err := model.Query[Entry]().With("user").WhereEq("report_id", report.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	attachments, err := model.Query[Attachment]().WhereEq("report_id", report.ID).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	byEntry := map[int64][]Attachment{}
	for _, attachment := range attachments {
		byEntry[attachment.EntryID] = append(byEntry[attachment.EntryID], attachment)
	}
	for i, entry := range entries {
		entries[i].Attachments = byEntry[entry.ID]
		if entry.Kind == kindNote {
			entries[i].BodyHTML = markdown.Note(entry.Body)
		}
	}

	return entries, nil
}

// products are the product names in use, so staff pick one instead of spelling it a second way.
func products(ctx context.Context) ([]string, error) {
	return model.Query[Report]().Where("product", "<>", "").Distinct().OrderBy("product").Pluck[string](ctx, "product")
}
