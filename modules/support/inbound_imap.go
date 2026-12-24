package support

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"time"

	"log/slog"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	laravel "go.laravel.com"
	"go.laravel.com/console"

	"tradehall/core/inmail"
)

// IMAPConfig is a mailbox to poll for support email, for providers with no inbound webhook, such
// as Google Workspace or Microsoft 365.
type IMAPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Mailbox  string
	// TLS connects with implicit TLS, as port 993 expects. Off only for a server on the same
	// private network.
	TLS bool
}

func (c IMAPConfig) enabled() bool {
	return c.Host != ""
}

// batchSize caps how many messages one fetch handles, so a flooded mailbox drains over a few
// minutes instead of holding one run open.
const batchSize = 50

// FetchMail reads unread messages from the mailbox, hands each to Receive, and marks it read. A
// message whose handling fails stays unread for the next run.
func FetchMail(ctx context.Context) (int, error) {
	config := laravel.ServicesOf[*Support](ctx).inbound.IMAP
	if !config.enabled() {
		return 0, nil
	}

	address := net.JoinHostPort(config.Host, fmt.Sprint(config.Port))
	dialer := &net.Dialer{Timeout: 30 * time.Second}
	var (
		conn *client.Client
		err  error
	)
	if config.TLS {
		conn, err = client.DialWithDialerTLS(dialer, address, &tls.Config{ServerName: config.Host})
	} else {
		conn, err = client.DialWithDialer(dialer, address)
	}
	if err != nil {
		return 0, fmt.Errorf("support: connecting to %s: %w", address, err)
	}
	defer conn.Logout()
	conn.Timeout = 2 * time.Minute

	if err := conn.Login(config.Username, config.Password); err != nil {
		return 0, fmt.Errorf("support: signing in to %s: %w", address, err)
	}
	if _, err := conn.Select(config.Mailbox, false); err != nil {
		return 0, fmt.Errorf("support: opening mailbox %s: %w", config.Mailbox, err)
	}

	criteria := imap.NewSearchCriteria()
	criteria.WithoutFlags = []string{imap.SeenFlag}
	uids, err := conn.UidSearch(criteria)
	if err != nil || len(uids) == 0 {
		return 0, err
	}
	if len(uids) > batchSize {
		uids = uids[:batchSize]
	}

	set := new(imap.SeqSet)
	set.AddNum(uids...)
	section := &imap.BodySectionName{Peek: true}
	messages := make(chan *imap.Message, len(uids))
	if err := conn.UidFetch(set, []imap.FetchItem{imap.FetchUid, section.FetchItem()}, messages); err != nil {
		return 0, err
	}

	handled := 0
	done := new(imap.SeqSet)
	for message := range messages {
		body := message.GetBody(section)
		if body == nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(body, maxEmailSize))
		if err != nil {
			return handled, err
		}

		email, err := inmail.Parse(raw)
		if err != nil {
			// Nothing will make an unreadable message readable, so it's marked read and left.
			slog.WarnContext(ctx, "support: skipped an unreadable email", "uid", message.Uid, "error", err)
			done.AddNum(message.Uid)
			continue
		}
		if _, err := Receive(ctx, email, "imap"); err != nil {
			slog.ErrorContext(ctx, "support: couldn't receive an email", "uid", message.Uid, "error", err)
			continue
		}
		done.AddNum(message.Uid)
		handled++
	}

	if done.Empty() {
		return handled, nil
	}

	return handled, conn.UidStore(done, imap.FormatFlagsOp(imap.AddFlags, true), []any{imap.SeenFlag}, nil)
}

// fetchMailCommand polls the support mailbox. It is scheduled every minute when SUPPORT_IMAP_HOST
// is set.
type fetchMailCommand struct{}

func (*fetchMailCommand) Name() string { return "support:fetch-mail" }
func (*fetchMailCommand) Description() string {
	return "Turn unread support email into tickets and replies"
}

func (*fetchMailCommand) Run(ctx context.Context, out *console.Console) error {
	handled, err := FetchMail(ctx)
	if err != nil {
		return err
	}

	out.Info(fmt.Sprintf("Received %d email(s).", handled))

	return nil
}
