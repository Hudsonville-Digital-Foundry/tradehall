package forms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"tradehall/core"
	"tradehall/core/access"
	"tradehall/core/activity"
	"tradehall/core/branding"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

// A form link lets someone fill in one request without signing in: a client who has no portal
// login or email yet, or someone the client hands the form to. The link works until the form is
// sent, staff turn it off, or it expires. Drafts are kept, so the person can come back to it.

const (
	// DefaultLinkDays is how long a new link works.
	DefaultLinkDays = 30
	// MaxLinkDays is the longest a link can work.
	MaxLinkDays = 90
	maxLinkFor  = 100
)

// ErrNoLink is returned when texting a request that has no working link.
var ErrNoLink = errors.New("this form has no working link")

func addFormLinks(ctx context.Context) error {
	return schema.Alter(ctx, "form_requests", func(table *schema.Blueprint) {
		table.String("link_hash").Nullable().Unique()
		table.Text("link_token").Nullable()
		table.String("link_for").Nullable()
		table.Timestamp("link_expires_at").Nullable()
		table.String("submitted_name").Nullable()
	})
}

// Link is a request's working link, as staff and tools see it.
type Link struct {
	URL       string    `json:"url"`
	For       *string   `json:"for"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

// LinkOf is the request's link, or nil when it has none.
func LinkOf(ctx context.Context, request Request) *Link {
	if request.LinkToken == nil || request.LinkExpiresAt == nil {
		return nil
	}

	return &Link{
		URL:       urls.To(ctx, linkPath(request.LinkToken.Value)),
		For:       request.LinkFor,
		ExpiresAt: *request.LinkExpiresAt,
		Expired:   !date.Now(ctx).Before(*request.LinkExpiresAt),
	}
}

func linkPath(token string) string {
	return "/f/" + token
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

// NewLink is who a link is for and how long it works.
type NewLink struct {
	// For names who'll fill it in, such as "Mary Kasa", for staff and the activity log.
	For  string
	Days int
}

// MakeLink gives a request a new link, replacing any earlier one, and returns it.
func MakeLink(ctx context.Context, request *Request, input NewLink) (*Link, error) {
	days := input.Days
	if days <= 0 {
		days = DefaultLinkDays
	}
	days = min(days, MaxLinkDays)

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)

	var linkFor *string
	if name := strings.TrimSpace(input.For); name != "" {
		name = string([]rune(name)[:min(len([]rune(name)), maxLinkFor)])
		linkFor = &name
	}
	expires := date.Now(ctx).AddDate(0, 0, days)
	encrypted := crypt.NewEncrypted(token)
	err := model.Update(ctx, request, db.Values{
		"link_hash":       hashToken(token),
		"link_token":      encrypted,
		"link_for":        linkFor,
		"link_expires_at": expires,
	})
	if err != nil {
		return nil, err
	}
	request.LinkToken, request.LinkFor, request.LinkExpiresAt = &encrypted, linkFor, &expires

	return LinkOf(ctx, *request), nil
}

// RevokeLink turns off a request's link.
func RevokeLink(ctx context.Context, request *Request) error {
	err := model.Update(ctx, request, db.Values{"link_hash": nil, "link_token": nil, "link_expires_at": nil})
	if err != nil {
		return err
	}
	request.LinkToken, request.LinkExpiresAt = nil, nil

	return nil
}

// TextLink texts the request's link to a phone number, which needn't belong to a contact.
func TextLink(ctx context.Context, request Request, phone string, by models.User) error {
	link := LinkOf(ctx, request)
	if link == nil || link.Expired {
		return ErrNoLink
	}
	number, ok := models.PhoneNumber(phone)
	if !ok {
		return errBadPhone
	}
	texter := core.RegistryFrom(ctx).Texter()
	if texter == nil {
		return core.ErrCantText
	}
	brand, err := branding.Current(ctx)
	if err != nil {
		return err
	}

	body := fmt.Sprintf("%s: please fill in %s: %s Reply STOP to opt out.", brand.Name, request.Title, link.URL)
	if err := texter.TextNow(ctx, number, body); err != nil {
		return err
	}

	to := number
	if link.For != nil {
		to = *link.For + " at " + number
	}
	_, err = activity.Record(ctx, activity.Entry{
		ClientID:    request.ClientID,
		UserID:      &by.ID,
		Module:      "forms",
		Description: fmt.Sprintf("%s texted a link to the form \"%s\" to %s", by.Name, request.Title, to),
		URL:         requestPath(request),
	})

	return err
}

var errBadPhone = errors.New("enter a US phone number with its area code")

// linkRequest loads the request a link points at. An unknown or turned-off link is not found.
func linkRequest(r *web.Request) (Request, *web.Response) {
	token := r.PathValue("token")
	if len(token) < 20 || len(token) > 100 {
		return Request{}, linkGone()
	}
	request, err := model.Query[Request]().WhereEq("link_hash", hashToken(token)).First(r)
	if db.IsNotFound(err) {
		return request, linkGone()
	}
	if err != nil {
		return request, web.Fail(err)
	}

	return request, nil
}

func linkGone() *web.Response {
	return web.Fail(&web.Error{Status: http.StatusNotFound, Message: "This link doesn't work any more. Ask whoever sent it for a new one."})
}

// private keeps a link page out of search engines and its address out of other sites' logs.
func private(res *web.Response) *web.Response {
	return res.WithHeader("Referrer-Policy", "no-referrer").WithHeader("X-Robots-Tag", "noindex, nofollow")
}

// linkShow handles GET /f/{token}: the form to fill in, or thanks once it's sent.
func linkShow(r *web.Request) *web.Response {
	request, failed := linkRequest(r)
	if failed != nil {
		return private(failed)
	}
	if err := branding.PageHead(r, request.Title, ""); err != nil {
		return web.Fail(err)
	}

	state := "open"
	switch {
	case request.Status == Submitted:
		state = "sent"
	case request.LinkExpiresAt != nil && !date.Now(r).Before(*request.LinkExpiresAt):
		state = "expired"
	}
	props := inertia.Props{"title": request.Title, "state": state, "token": r.PathValue("token")}
	if state == "open" {
		record, err := recordOf(r, request)
		if err != nil {
			return web.Fail(err)
		}
		var recordTitle string
		if record != nil {
			recordTitle = record.Title
		}
		props["request"] = map[string]any{
			"id": request.ID, "answers": request.Answers.V, "due_on": request.DueOn,
			"created_at": request.CreatedAt, "updated_at": request.UpdatedAt,
		}
		props["questions"] = publicQuestions(request.Questions.V)
		props["message_html"] = markdown.NoteOf(request.Message)
		props["intro"] = introOf(r, request)
		props["record_title"] = recordTitle
	}

	return private(inertia.Render("Forms/Link", props))
}

func linkSubmit(r *web.Request) *web.Response {
	return linkSave(r, true)
}

func linkDraft(r *web.Request) *web.Response {
	return linkSave(r, false)
}

func linkSave(r *web.Request, final bool) *web.Response {
	request, failed := linkRequest(r)
	if failed != nil {
		return private(failed)
	}
	if request.LinkExpiresAt != nil && !date.Now(r).Before(*request.LinkExpiresAt) {
		return web.Fail(fieldError("form", "This link has expired. Ask whoever sent it for a new one."))
	}

	answers, uploads, failed := readSubmission(r)
	if failed != nil {
		return failed
	}
	by := Submitter{Name: "Someone with the link"}
	if request.LinkFor != nil {
		by.Name = *request.LinkFor
	}
	_, problems, err := save(r, request, by, answers, uploads, final)
	if errors.Is(err, ErrNotOpen) {
		return web.Fail(fieldError("form", "This form was already sent. Ask whoever sent it to reopen it if something needs changing."))
	}
	if err != nil {
		return web.Fail(err)
	}
	if len(problems) > 0 {
		return invalid(problems)
	}

	if final {
		inertia.Flash(r, "toast", "Thanks. Your answers were sent.")
	} else {
		inertia.Flash(r, "toast", "Saved. Open the same link any time to finish.")
	}

	return private(web.Redirect(linkPath(r.PathValue("token"))))
}

// linkFile lets the person see a file they attached, while the form is still open.
func linkFile(r *web.Request) *web.Response {
	request, failed := linkRequest(r)
	if failed != nil {
		return private(failed)
	}
	if request.Status != Open || (request.LinkExpiresAt != nil && !date.Now(r).Before(*request.LinkExpiresAt)) {
		return private(linkGone())
	}

	return private(download(r, request))
}

type LinkInput struct {
	For  string `json:"for"`
	Days int    `json:"days"`
}

// storeLink handles POST /form-requests/{request}/link: a new link, replacing any earlier one.
func storeLink(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, sendRequests); err != nil {
		return web.Fail(err)
	}
	request, err := staffRequest(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Bind[LinkInput]()
	if err != nil {
		return web.Fail(err)
	}
	if input.Days < 0 || input.Days > MaxLinkDays {
		return web.Fail(fieldError("days", fmt.Sprintf("Pick up to %d days.", MaxLinkDays)))
	}
	if _, err := MakeLink(r, &request, NewLink{For: input.For, Days: input.Days}); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Link ready. Copy it or text it. Any earlier link stopped working.")

	return web.Redirect(requestPath(request))
}

// destroyLink handles DELETE /form-requests/{request}/link.
func destroyLink(r *web.Request) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), sendRequests); err != nil {
		return web.Fail(err)
	}
	request, err := staffRequest(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}
	if err := RevokeLink(r, &request); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Link turned off.")

	return web.Redirect(requestPath(request))
}

type LinkTextInput struct {
	Phone string `json:"phone"`
}

// storeLinkText handles POST /form-requests/{request}/link/texts.
func storeLinkText(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if err := access.Authorize(r, user, sendRequests); err != nil {
		return web.Fail(err)
	}
	request, err := staffRequest(r, sendRequests)
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Bind[LinkTextInput]()
	if err != nil {
		return web.Fail(err)
	}
	if failed := textProblem(TextLink(r, request, input.Phone, *user)); failed != nil {
		return failed
	}

	inertia.Flash(r, "toast", "Link texted.")

	return web.Redirect(requestPath(request))
}

func textProblem(err error) *web.Response {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errBadPhone):
		return web.Fail(fieldError("phone", "Enter a US phone number with its area code."))
	case errors.Is(err, ErrNoLink):
		return web.Fail(fieldError("phone", "Make a new link first. This one is off or expired."))
	case errors.Is(err, core.ErrOptedOut):
		return web.Fail(fieldError("phone", "That number replied STOP, so it can't be texted."))
	case errors.Is(err, core.ErrCantText):
		return web.Fail(fieldError("phone", "Texting isn't set up. Copy the link and send it yourself."))
	}

	return web.Fail(err)
}
