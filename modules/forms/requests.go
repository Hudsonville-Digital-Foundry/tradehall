package forms

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gabriel-vasile/mimetype"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"
	"go.laravel.com/str"

	"tradehall/core/fields"
	"tradehall/core/files"
	"tradehall/core/models"
)

// ErrNotOpen is returned when submitting a request that was already submitted.
var ErrNotOpen = errors.New("this form was already submitted")

// RequestSent is dispatched when staff send a form to a client. Link is set when the form goes out
// as a link staff copy or text, and then the client's contacts aren't emailed.
type RequestSent struct {
	Request Request
	By      models.User
	Link    *Link
}

// FormSubmitted is dispatched when a client submits a form. Created says the submission made the
// record it's now attached to. By is the signed-in person who sent it; it's empty (ID 0) when the
// form came in through a link, and Person names who the link was for.
type FormSubmitted struct {
	Request Request
	Form    Form
	By      models.User
	Person  string
	Created bool
}

// ByLink says the form came in through a link, from someone who wasn't signed in.
func (e FormSubmitted) ByLink() bool {
	return e.By.ID == 0
}

// Submitter is who sends a form: a signed-in user, or, through a link, only a name.
type Submitter struct {
	User *models.User
	Name string
}

func (s Submitter) name() string {
	if s.User != nil {
		return s.User.Name
	}

	return s.Name
}

// Destination is the record a request is attached to.
type Destination struct {
	Type string
	ID   int64
}

// NewRequest is a form to send to a client.
type NewRequest struct {
	ClientID int64
	Record   *Destination
	DueOn    *date.Date
	Message  string
	// Link, when set, makes a link to fill it in without signing in, instead of emailing the
	// client's contacts.
	Link *NewLink
}

// NewFile is a file uploaded to a file question.
type NewFile struct {
	Name string
	Data []byte
}

// Send asks a client to fill in a form, and emails them, or makes a link to it when input.Link is
// set.
func Send(ctx context.Context, form Form, input NewRequest, by models.User) (Request, error) {
	request, err := newRequest(ctx, form, input, &by.ID)
	if err != nil {
		return Request{}, err
	}
	sent := RequestSent{Request: request, By: by}
	if input.Link != nil {
		if sent.Link, err = MakeLink(ctx, &request, *input.Link); err != nil {
			return Request{}, err
		}
		sent.Request = request
	}

	return request, event.Dispatch(ctx, sent)
}

// Start opens a request for a form clients can start themselves, such as a new project request.
func Start(ctx context.Context, form Form, clientID int64) (Request, error) {
	return newRequest(ctx, form, NewRequest{ClientID: clientID}, nil)
}

func newRequest(ctx context.Context, form Form, input NewRequest, by *int64) (Request, error) {
	request := Request{
		FormID:      form.ID,
		ClientID:    input.ClientID,
		Title:       form.Name,
		Questions:   form.Questions,
		Answers:     db.JSON[Answers]{V: Answers{}},
		DueOn:       input.DueOn,
		RequestedBy: by,
	}
	if message := strings.TrimSpace(input.Message); message != "" {
		request.Message = &message
	}
	if input.Record != nil {
		record, err := attachable(ctx, input.ClientID, *input.Record)
		if err != nil {
			return Request{}, err
		}
		request.RecordType, request.RecordID = &input.Record.Type, &input.Record.ID
		request.Title = fmt.Sprintf("%s: %s", form.Name, record.Title)
	}

	return request, model.Create(ctx, &request)
}

// ErrNotAttachable is returned for a record that doesn't exist or belongs to another client.
var ErrNotAttachable = errors.New("that record isn't one of this client's")

func attachable(ctx context.Context, clientID int64, destination Destination) (Record, error) {
	target, ok := targetOf(ctx, destination.Type)
	if !ok {
		return Record{}, ErrNotAttachable
	}
	record, err := target.Find(ctx, destination.ID)
	if db.IsNotFound(err) || (err == nil && record.ClientID != clientID) {
		return Record{}, ErrNotAttachable
	}

	return record, err
}

// Submit checks a client's answers and, when they're complete, stores them, fills the fields the
// questions map to, creates the record the form makes, and dispatches FormSubmitted. problems are
// keyed answers.<question key> for the client to fix.
func Submit(ctx context.Context, request Request, by models.User, raw Answers, uploads map[string][]NewFile) (Request, map[string]string, error) {
	return save(ctx, request, Submitter{User: &by}, raw, uploads, true)
}

// SaveDraft keeps a client's answers so far without submitting, so they can finish later.
// Required questions may still be empty, but answers given must be valid.
func SaveDraft(ctx context.Context, request Request, by models.User, raw Answers, uploads map[string][]NewFile) (Request, map[string]string, error) {
	return save(ctx, request, Submitter{User: &by}, raw, uploads, false)
}

func save(ctx context.Context, request Request, by Submitter, raw Answers, uploads map[string][]NewFile, final bool) (Request, map[string]string, error) {
	if request.Status != Open {
		return request, nil, ErrNotOpen
	}

	answers, problems, err := cleanAnswers(ctx, request.Questions.V, raw, final)
	if err != nil {
		return request, nil, err
	}
	for _, question := range request.Questions.V {
		if question.Type != File {
			continue
		}
		given := uploads[question.Key]
		switch {
		case len(given) > maxFilesPerQuestion:
			problems["answers."+question.Key] = fmt.Sprintf("Attach up to %d files.", maxFilesPerQuestion)
		case final && len(given) == 0 && question.Required && request.Answers.V[question.Key] == nil:
			problems["answers."+question.Key] = fmt.Sprintf("%s is required.", question.Label)
		}
	}
	if len(problems) > 0 {
		return request, problems, nil
	}

	form, err := model.Find[Form](ctx, request.FormID)
	if err != nil {
		return request, nil, err
	}
	disk, err := files.Uploads(ctx)
	if err != nil {
		return request, nil, err
	}

	var stored []Upload
	created := false
	err = db.Transaction(ctx, func(ctx context.Context) error {
		for _, question := range request.Questions.V {
			if question.Type != File {
				continue
			}
			given := uploads[question.Key]
			if len(given) == 0 {
				// A reopened request keeps the files sent the first time unless new ones replace them.
				if earlier := request.Answers.V[question.Key]; earlier != nil {
					answers[question.Key] = earlier
				}
				continue
			}
			list := []map[string]any{}
			for _, file := range given {
				upload, err := storeFile(ctx, disk, request, question.Key, file)
				if err != nil {
					return err
				}
				stored = append(stored, upload)
				list = append(list, map[string]any{"id": upload.ID, "name": upload.Name, "size": upload.Size})
			}
			answers[question.Key] = list
		}

		if !final {
			return model.Update(ctx, &request, db.Values{"answers": db.JSON[Answers]{V: answers}})
		}

		now := date.Now(ctx)
		values := db.Values{
			"status":         Submitted,
			"answers":        db.JSON[Answers]{V: answers},
			"submitted_by":   nil,
			"submitted_name": nil,
			"submitted_at":   now,
		}
		user := models.User{}
		if by.User != nil {
			user = *by.User
			values["submitted_by"] = user.ID
		} else {
			values["submitted_name"] = by.Name
		}
		err := model.Update(ctx, &request, values)
		if err != nil {
			return err
		}

		created, err = fill(ctx, &request, form, answers)
		if err != nil {
			return err
		}

		return event.Dispatch(ctx, FormSubmitted{Request: request, Form: form, By: user, Person: by.name(), Created: created})
	})
	if err != nil {
		for _, upload := range stored {
			_ = disk.Delete(context.WithoutCancel(ctx), upload.Path)
		}

		return request, nil, err
	}

	return request, nil, nil
}

// cleanAnswers checks answers to every question but file ones. When final, required questions must
// have one. problems are keyed answers.<question key>.
func cleanAnswers(ctx context.Context, questions []Question, raw Answers, final bool) (Answers, map[string]string, error) {
	answers := Answers{}
	problems := map[string]string{}
	for _, question := range questions {
		if question.Type == File {
			continue
		}
		value, problem, err := cleanAnswer(ctx, question, raw[question.Key])
		if err != nil {
			return nil, nil, err
		}
		if final && problem == "" && value == nil && question.Required {
			problem = fmt.Sprintf("%s is required.", question.Label)
		}
		if problem != "" {
			problems["answers."+question.Key] = problem
			continue
		}
		if value != nil {
			answers[question.Key] = value
		}
	}

	return answers, problems, nil
}

// fill copies mapped answers into the client's and the record's fields, creating the record first
// when the form makes one.
func fill(ctx context.Context, request *Request, form Form, answers Answers) (bool, error) {
	clientValues := map[string]any{}
	recordValues := map[string]any{}
	own := map[string]any{}
	for _, question := range request.Questions.V {
		answer, ok := answers[question.Key]
		if !ok {
			continue
		}
		switch {
		case strings.HasPrefix(question.MapsTo, "client.custom."):
			clientValues[strings.TrimPrefix(question.MapsTo, "client.custom.")] = answer
		case strings.HasPrefix(question.MapsTo, "record.custom."):
			recordValues[strings.TrimPrefix(question.MapsTo, "record.custom.")] = answer
		case strings.HasPrefix(question.MapsTo, "record."):
			own[strings.TrimPrefix(question.MapsTo, "record.")] = answer
		}
	}

	created := false
	switch {
	case request.RecordType != nil && request.RecordID != nil:
		target, ok := targetOf(ctx, *request.RecordType)
		if ok && len(own) > 0 && target.Apply != nil {
			if err := target.Apply(ctx, *request.RecordID, own); err != nil {
				return false, err
			}
		}
	case form.Creates != "":
		target, ok := targetOf(ctx, form.Creates)
		if ok && target.Create != nil {
			id, err := target.Create(ctx, *request, own)
			if err != nil {
				return false, err
			}
			record, err := target.Find(ctx, id)
			if err != nil {
				return false, err
			}
			err = model.Update(ctx, request, db.Values{
				"record_type": target.Kind,
				"record_id":   id,
				"title":       fmt.Sprintf("%s: %s", form.Name, record.Title),
			})
			if err != nil {
				return false, err
			}
			kind := target.Kind
			request.RecordType, request.RecordID = &kind, &id
			created = true
		}
	}

	if err := saveFields(ctx, "client", request.ClientID, clientValues); err != nil {
		return false, err
	}
	if request.RecordType != nil && request.RecordID != nil {
		if err := saveFields(ctx, *request.RecordType, *request.RecordID, recordValues); err != nil {
			return false, err
		}
	}

	return created, nil
}

// saveFields stores the mapped answers that fit their custom fields. One that doesn't, such as a
// choice the field no longer offers, stays only in the answers.
func saveFields(ctx context.Context, entity string, recordID int64, input map[string]any) error {
	if len(input) == 0 {
		return nil
	}
	if _, ok := fields.From(ctx).Entity(entity); !ok {
		return nil
	}

	values, _, err := fields.Validate(ctx, entity, input, false)
	if err != nil || len(values) == 0 {
		return err
	}

	return fields.Save(ctx, entity, recordID, values)
}

func storeFile(ctx context.Context, disk *files.Disk, request Request, question string, file NewFile) (Upload, error) {
	detected := mimetype.Detect(file.Data)
	p := fmt.Sprintf("forms/%d/%s%s", request.ID, strings.ToLower(str.Random(24)), detected.Extension())
	if err := disk.Put(ctx, p, file.Data); err != nil {
		return Upload{}, err
	}
	upload := Upload{
		RequestID:   request.ID,
		Question:    question,
		Name:        cleanName(file.Name),
		ContentType: detected.String(),
		Size:        int64(len(file.Data)),
		Path:        p,
	}
	if err := model.Create(ctx, &upload); err != nil {
		_ = disk.Delete(context.WithoutCancel(ctx), p)
		return Upload{}, err
	}

	return upload, nil
}

// Reopen lets the client change a submitted form. Their answers stay filled in.
func Reopen(ctx context.Context, request *Request) error {
	return model.Update(ctx, request, db.Values{"status": Open, "submitted_at": nil, "submitted_by": nil, "submitted_name": nil})
}

// Delete removes a request and its files.
func Delete(ctx context.Context, request Request) error {
	uploads, err := model.Query[Upload]().WhereEq("request_id", request.ID).Get(ctx)
	if err != nil {
		return err
	}
	if err := model.Delete(ctx, &request); err != nil {
		return err
	}
	if len(uploads) == 0 {
		return nil
	}

	disk, err := files.Uploads(ctx)
	if err != nil {
		return err
	}
	for _, upload := range uploads {
		_ = disk.Delete(ctx, upload.Path)
	}

	return nil
}

// ForRecord lists the requests attached to a record, newest first, for the record's own pages.
// Nothing is listed when the forms module isn't installed.
func ForRecord(ctx context.Context, kind string, id int64) ([]Request, error) {
	if !installed(ctx) {
		return []Request{}, nil
	}

	return model.Query[Request]().WhereEq("record_type", kind).WhereEq("record_id", id).OrderByDesc("id").Get(ctx)
}
