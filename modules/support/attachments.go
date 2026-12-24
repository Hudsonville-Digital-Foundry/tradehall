package support

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/str"
	"go.laravel.com/web"

	"tradehall/core/access"
	"tradehall/core/files"
	"tradehall/core/models"
	"tradehall/core/tools"
)

const (
	// maxAttachments and maxAttachmentKB bound one reply's files, from the browser or email.
	maxAttachments  = 5
	maxAttachmentKB = 10 * 1024
)

// TicketAttachment is a file on a reply. The file lives on the uploads disk (core/files), which is
// the storage volume or the bucket.
type TicketAttachment struct {
	ID            int64     `json:"id"`
	TicketID      int64     `json:"ticket_id"`
	TicketReplyID int64     `json:"ticket_reply_id"`
	Name          string    `json:"name"`
	ContentType   string    `json:"content_type"`
	Size          int64     `json:"size"`
	Path          string    `json:"-"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func createTicketAttachmentsTable(ctx context.Context) error {
	return schema.Create(ctx, "ticket_attachments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("ticket_id").Constrained().CascadeOnDelete()
		table.ForeignID("ticket_reply_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("content_type")
		table.BigInteger("size")
		table.String("path")
		table.Timestamps()
	})
}

// fromUploads reads a form's files.
func fromUploads(uploads []*web.Upload) ([]NewAttachment, error) {
	var attachments []NewAttachment
	for _, upload := range uploads {
		if upload == nil {
			continue
		}
		file, err := upload.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			return nil, err
		}
		attachments = append(attachments, NewAttachment{Name: upload.Name, Data: data})
	}

	return attachments, nil
}

// attach stores the files and records them on the reply. Files already stored are deleted if a
// later one fails, so a failed reply leaves nothing behind.
func attach(ctx context.Context, reply TicketReply, attachments []NewAttachment) ([]TicketAttachment, error) {
	if len(attachments) == 0 {
		return nil, nil
	}

	disk, err := files.Uploads(ctx)
	if err != nil {
		return nil, err
	}

	var stored []TicketAttachment
	cleanUp := func() {
		for _, a := range stored {
			_ = disk.Delete(context.WithoutCancel(ctx), a.Path)
		}
	}

	for _, attachment := range attachments {
		detected := mimetype.Detect(attachment.Data)
		name := files.CleanName(attachment.Name)
		p := fmt.Sprintf("tickets/%d/%s%s", reply.TicketID, strings.ToLower(str.Random(24)), detected.Extension())
		if err := disk.Put(ctx, p, attachment.Data); err != nil {
			cleanUp()
			return nil, err
		}

		record := TicketAttachment{
			TicketID:      reply.TicketID,
			TicketReplyID: reply.ID,
			Name:          name,
			ContentType:   detected.String(),
			Size:          int64(len(attachment.Data)),
			Path:          p,
		}
		stored = append(stored, record)
		if err := model.Create(ctx, &stored[len(stored)-1]); err != nil {
			cleanUp()
			return nil, err
		}
	}

	return stored, nil
}

// showAttachment downloads a file for staff who can see tickets.
func showAttachment(r *web.Request) *web.Response {
	return staffAttachment(r, download)
}

// previewAttachment shows a picture or PDF in the browser for staff.
func previewAttachment(r *web.Request) *web.Response {
	return staffAttachment(r, preview)
}

// thumbnailAttachment shows a small copy of a picture for staff.
func thumbnailAttachment(r *web.Request) *web.Response {
	return staffAttachment(r, thumbnail)
}

// portalAttachment downloads a file for the ticket's client, except files on internal notes.
func portalAttachment(r *web.Request) *web.Response {
	return clientAttachment(r, download)
}

func portalPreviewAttachment(r *web.Request) *web.Response {
	return clientAttachment(r, preview)
}

func portalThumbnailAttachment(r *web.Request) *web.Response {
	return clientAttachment(r, thumbnail)
}

type answer func(r *web.Request, disk *files.Disk, attachment TicketAttachment) *web.Response

func staffAttachment(r *web.Request, respond answer) *web.Response {
	if err := access.Authorize(r, models.CurrentUser(r), viewTickets); err != nil {
		return web.Fail(err)
	}

	ticket, err := staffTicket(r, viewTickets)
	if err != nil {
		return web.Fail(err)
	}

	return serveAttachment(r, ticket, true, respond)
}

func clientAttachment(r *web.Request, respond answer) *web.Response {
	ticket, failed := portalTicket(r, models.CurrentUser(r))
	if failed != nil {
		return failed
	}

	return serveAttachment(r, ticket, false, respond)
}

func serveAttachment(r *web.Request, ticket Ticket, staff bool, respond answer) *web.Response {
	attachment, err := model.Query[TicketAttachment]().
		WhereEq("ticket_id", ticket.ID).
		WhereEq("id", r.PathValue("attachment")).
		First(r)
	if err != nil {
		return web.Fail(err)
	}

	if !staff {
		reply, err := model.Find[TicketReply](r, attachment.TicketReplyID)
		if err != nil {
			return web.Fail(err)
		}
		if reply.Internal {
			return web.Abort(http.StatusNotFound)
		}
	}

	disk, err := files.Uploads(r)
	if err != nil {
		return web.Fail(err)
	}

	return respond(r, disk, attachment)
}

// download is always a download, which Laravel sends with nosniff and a sandbox policy, so an
// HTML file can't run as this site.
func download(r *web.Request, disk *files.Disk, attachment TicketAttachment) *web.Response {
	return disk.Download(r, attachment.Path, attachment.Name)
}

// preview shows pictures and PDFs inline. Their types come from the file's bytes, not its name,
// and go out with nosniff, so nothing else can be passed off as one.
func preview(r *web.Request, disk *files.Disk, attachment TicketAttachment) *web.Response {
	if !files.IsImage(attachment.ContentType) && attachment.ContentType != pdfType {
		return web.Abort(http.StatusNotFound)
	}

	return disk.Show(r, attachment.Path, attachment.ContentType).Then(func(_ *web.Request, res *web.Response) error {
		// The stored name is random; a browser saving or titling the file should use the real one.
		if disposition := mime.FormatMediaType("inline", map[string]string{"filename": attachment.Name}); disposition != "" {
			res.Header.Set("Content-Disposition", disposition)
		}
		if attachment.ContentType == pdfType {
			// Browsers refuse to run their PDF viewer under a sandbox policy, so a PDF gets one
			// that still loads nothing else and only frames into this site.
			res.Header.Set("Content-Security-Policy", "default-src 'none'; object-src 'self'; frame-ancestors 'self'")
		}
		return nil
	})
}

func thumbnail(r *web.Request, disk *files.Disk, attachment TicketAttachment) *web.Response {
	if !files.IsImage(attachment.ContentType) {
		return web.Abort(http.StatusNotFound)
	}

	return disk.Thumbnail(r, attachment.Path, attachment.ContentType)
}

const pdfType = "application/pdf"

// modelImageSize is the longest side the Claude API looks at without scaling a picture down itself.
const modelImageSize = 1568

// maxTextKB is how much of a text file the attachment tool returns.
const maxTextKB = 100

type attachmentInput struct {
	TicketID     int64 `json:"ticket_id"`
	AttachmentID int64 `json:"attachment_id"`
}

func attachmentTool(ctx context.Context, call tools.Invocation) (any, error) {
	input, err := tools.Input[attachmentInput](call)
	if err != nil {
		return nil, err
	}
	ticket, err := find(ctx, call.User, input.TicketID, viewTickets)
	if err != nil {
		return nil, err
	}
	attachment, err := model.Query[TicketAttachment]().
		WhereEq("ticket_id", ticket.ID).
		WhereEq("id", input.AttachmentID).
		First(ctx)
	if db.IsNotFound(err) {
		return nil, tools.NotFound("attachment on this ticket")
	} else if err != nil {
		return nil, err
	}

	disk, err := files.Uploads(ctx)
	if err != nil {
		return nil, err
	}
	data, err := disk.Get(ctx, attachment.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, tools.NotFound("stored file for that attachment")
	} else if err != nil {
		return nil, err
	}

	result := map[string]any{"attachment": attachment}
	file := tools.File{
		Name:        attachment.Name,
		ContentType: attachment.ContentType,
		URI:         strings.TrimSuffix(config.From(ctx).App.URL, "/") + fmt.Sprintf("/tickets/%d/attachments/%d", ticket.ID, attachment.ID),
		Data:        data,
	}

	switch {
	case files.IsImage(attachment.ContentType):
		small, err := files.Shrink(ctx, data, modelImageSize)
		if errors.Is(err, files.ErrImageTooLarge) {
			result["note"] = "The picture is too large to open here; ask a person to look at it."
			return result, nil
		} else if err != nil {
			result["note"] = "The picture couldn't be read: " + err.Error()
			return result, nil
		}
		file.ContentType, file.Data = "image/jpeg", small
	case attachment.ContentType == pdfType:
	case strings.HasPrefix(attachment.ContentType, "text/") || attachment.ContentType == "application/json":
		text := data
		if len(text) > maxTextKB*1024 {
			text = text[:maxTextKB*1024]
			result["truncated"] = true
		}
		result["text"] = strings.ToValidUTF8(string(text), "")
		return result, nil
	default:
		result["note"] = "This kind of file can't be opened here; ask a person to download it from the ticket."
		return result, nil
	}

	return tools.WithFiles{Result: result, Files: []tools.File{file}}, nil
}
