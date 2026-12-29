package forms

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/markdown"
	"tradehall/core/models"
)

type StartInput struct {
	FormID int64 `json:"form_id"`
}

func (f *StartInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.FormID, rule.Required))
}

// Submission is a filled-in form: answers by question key, and files for file questions.
type Submission struct {
	Answers Answers                  `json:"answers"`
	Files   map[string][]*web.Upload `json:"files"`
}

// portalIndex lists the client's forms to fill in, those they've sent, and those they can start.
func portalIndex(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if _, ok, err := access.PortalClient(r, user, portalForms); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(http.StatusNotFound)
	}

	visible, err := visibleRequests(r, user, portalForms)
	if err != nil {
		return web.Fail(err)
	}
	requests, err := model.Query[Request]().Scope(visible).OrderBy("status").OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	startable, err := model.Query[Form]().WhereNull("archived_at").WhereEq("clients_can_start", true).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Forms/Portal/Index", inertia.Props{"requests": requests, "startable": startable})
}

func portalStart(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user.ClientID == nil {
		return web.Abort(http.StatusNotFound)
	}
	clientID := *user.ClientID
	if allowed, err := access.MayUseForClient(r, user, portalForms, clientID); err != nil {
		return web.Fail(err)
	} else if !allowed {
		return web.Abort(http.StatusNotFound)
	}

	input, err := r.Validate[StartInput]()
	if err != nil {
		return web.Fail(err)
	}
	form, err := model.Query[Form]().
		WhereEq("id", input.FormID).
		WhereNull("archived_at").
		WhereEq("clients_can_start", true).
		First(r)
	if err != nil {
		return web.Fail(err)
	}

	// An unfinished one they started before is picked up again instead of starting another.
	existing, err := model.Query[Request]().
		WhereEq("form_id", form.ID).
		WhereEq("client_id", clientID).
		WhereEq("status", Open).
		WhereNull("requested_by").
		WhereNull("record_id").
		First(r)
	if err == nil {
		return web.Redirect(portalPath(existing))
	}

	request, err := Start(r, form, clientID)
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(portalPath(request))
}

func portalShow(r *web.Request) *web.Response {
	request, failed := portalRequest(r)
	if failed != nil {
		return failed
	}
	record, err := recordOf(r, request)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Forms/Portal/Show", inertia.Props{
		"request":      request,
		"message_html": markdown.NoteOf(request.Message),
		"questions":    rendered(request.Questions.V),
		"record":       record,
		"intro":        introOf(r, request),
	})
}

func portalSubmit(r *web.Request) *web.Response {
	return portalSave(r, true)
}

// portalDraft saves the answers so far, for a client who'll finish later.
func portalDraft(r *web.Request) *web.Response {
	return portalSave(r, false)
}

func portalSave(r *web.Request, final bool) *web.Response {
	user := models.CurrentUser(r)
	request, failed := portalRequest(r)
	if failed != nil {
		return failed
	}

	answers, uploads, failed := readSubmission(r)
	if failed != nil {
		return failed
	}

	save := Submit
	if !final {
		save = SaveDraft
	}
	submitted, problems, err := save(r, request, *user, answers, uploads)
	if errors.Is(err, ErrNotOpen) {
		return web.Fail(fieldError("form", "This form was already sent. Ask us to reopen it to make changes."))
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
		inertia.Flash(r, "toast", "Saved. Come back any time to finish.")
	}

	return web.Redirect(portalPath(submitted))
}

// readSubmission reads a posted form's answers and files.
func readSubmission(r *web.Request) (Answers, map[string][]NewFile, *web.Response) {
	input, err := r.Bind[Submission]()
	if err != nil {
		return nil, nil, web.Fail(err)
	}
	uploads := map[string][]NewFile{}
	for key, given := range input.Files {
		for _, upload := range given {
			if upload == nil {
				continue
			}
			if upload.Size > maxFileKB*1024 {
				return nil, nil, web.Fail(fieldError("answers."+key, fmt.Sprintf("Each file must be under %d MB.", maxFileKB/1024)))
			}
			file, err := upload.Open()
			if err != nil {
				return nil, nil, web.Fail(err)
			}
			data, err := io.ReadAll(file)
			file.Close()
			if err != nil {
				return nil, nil, web.Fail(err)
			}
			uploads[key] = append(uploads[key], NewFile{Name: upload.Name, Data: data})
		}
	}

	answers := Answers{}
	for key, value := range input.Answers {
		answers[key] = listed(value)
	}

	return answers, uploads, nil
}

func portalFile(r *web.Request) *web.Response {
	request, failed := portalRequest(r)
	if failed != nil {
		return failed
	}

	return download(r, request)
}

func portalRequest(r *web.Request) (Request, *web.Response) {
	request, err := model.FromRoute[Request](r, "request")
	if err != nil {
		return Request{}, web.Fail(err)
	}
	user := models.CurrentUser(r)
	if user.IsStaff() {
		return Request{}, web.Abort(http.StatusNotFound)
	}
	if err := access.AuthorizeRecord(r, user, portalForms, requestRecord(request)); err != nil {
		return Request{}, web.Fail(err)
	}

	return request, nil
}

func portalPath(request Request) string {
	return fmt.Sprintf("/portal/forms/%d", request.ID)
}

// cleanName keeps the name people see, without folders or control characters.
func cleanName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	if len(name) > 200 {
		ext := path.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:200-len(ext)] + ext
	}

	return name
}

// listed turns a form post's maps with keys 0, 1, 2 into lists, as JSON would have sent them.
func listed(value any) any {
	switch v := value.(type) {
	case []any:
		for i := range v {
			v[i] = listed(v[i])
		}
		return v
	case map[string]any:
		list := make([]any, len(v))
		for key, item := range v {
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(v) {
				return v
			}
			list[i] = listed(item)
		}
		return list
	}

	return value
}
