package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"go.laravel.com/broadcast"
	"go.laravel.com/broadcasttest"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"tradehall/core"
	"tradehall/core/live"
	"tradehall/core/models"
	"tradehall/modules/agents"
	"tradehall/modules/chat"
	"tradehall/modules/support"
	"tradehall/tests"
)

func liveListener(channel, event string) string {
	return fmt.Sprintf(`{"channel":{"name":%q,"type":"private"},"events":[%q]}`, channel, event)
}

// broadcastsOn are the channels the broadcasts of an event went out on, in order, leaving out the
// first skip broadcasts.
func broadcastsOn(broadcasts *broadcasttest.Fake, event string, skip ...int) []string {
	channels := []string{}
	sent := broadcasts.Named(event)
	if len(skip) > 0 {
		sent = sent[min(skip[0], len(sent)):]
	}
	for _, b := range sent {
		for _, channel := range b.Channels {
			channels = append(channels, channel.String())
		}
	}

	return channels
}

func mayFollow(t *testing.T, c *laraveltest.Client, user *models.User, channels ...string) []string {
	t.Helper()

	asked := []broadcast.Channel{}
	for _, name := range channels {
		var channel broadcast.Channel
		if err := channel.UnmarshalText([]byte(name)); err != nil {
			t.Fatal(err)
		}
		asked = append(asked, channel)
	}
	allowed, err := live.Authorize(c.Context(), user, core.RegistryFrom(c.Context()).LiveChannels(), asked)
	if err != nil {
		t.Fatal(err)
	}

	return allowed
}

func TestAnIncomingTextUpdatesTheOpenInboxAndBadge(t *testing.T) {
	c := withTwilio(t)
	newFakeTwilio(c)
	staff := tests.Owner(c)

	tests.Page(c.ActingAs(staff).Get("/support/texts").AssertOK(), "Support/Texts").
		AssertSee(liveListener("support.texts", "TextsChanged"))

	broadcasts := broadcasttest.New(c)
	postText(c, "+16165550777", "The register is frozen")

	if got := broadcastsOn(broadcasts, "TextsChanged"); !slices.Contains(got, "private-support.texts") {
		t.Errorf("an incoming text broadcast on %v, want private-support.texts", got)
	}
	stored, err := live.Since(c.Context(), []string{"private-support.texts"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) == 0 || stored[len(stored)-1].Event != "TextsChanged" {
		t.Errorf("open pages would receive %+v, want TextsChanged", stored)
	}
}

func TestTicketChangesReachStaffAndThePortalButInternalNotesStayStaffOnly(t *testing.T) {
	c := tests.New(t)
	staff := tests.Owner(c)
	client, contact, ticket := openTicket(t, c)
	staffPage := fmt.Sprintf("support.tickets.%d", ticket.ID)
	portalPage := fmt.Sprintf("support.portal.tickets.%d", ticket.ID)

	tests.Page(c.ActingAs(staff).Get(fmt.Sprintf("/tickets/%d", ticket.ID)).AssertOK(), "Support/Show").
		AssertSee(liveListener(staffPage, "TicketChanged"))
	tests.Page(c.ActingAs(contact).Get(fmt.Sprintf("/portal/tickets/%d", ticket.ID)).AssertOK(), "Support/Portal/Show").
		AssertSee(liveListener(portalPage, "TicketChanged"))
	c.ActingAs(contact).Get("/portal/tickets").AssertOK().
		AssertSee(liveListener(fmt.Sprintf("support.portal.clients.%d", client.ID), "TicketChanged"))

	broadcasts := broadcasttest.New(c)
	c.ActingAs(staff).Post(fmt.Sprintf("/tickets/%d/replies", ticket.ID), url.Values{
		"body": {"Their ISP owes us a call back."}, "internal": {"true"},
	}).AssertRedirectContains("/")
	got := broadcastsOn(broadcasts, "TicketChanged")
	if !slices.Contains(got, "private-"+staffPage) || slices.Contains(got, "private-"+portalPage) {
		t.Errorf("an internal note broadcast on %v, want the staff channel only", got)
	}

	before := len(broadcasts.Named("TicketChanged"))
	c.ActingAs(staff).Post(fmt.Sprintf("/tickets/%d/replies", ticket.ID), url.Values{"body": {"Try restarting the router."}}).AssertRedirectContains("/")
	if got := broadcastsOn(broadcasts, "TicketChanged", before); !slices.Contains(got, "private-"+portalPage) || !slices.Contains(got, "private-support.tickets") {
		t.Errorf("a reply broadcast on %v, want the ticket list, the ticket and the portal", got)
	}
}

func TestPagesFollowOnlyChannelsThePersonMaySee(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	viewer := tests.StaffWith(c, "support.tickets.view")
	client, contact, ticket := openTicket(t, c)
	_, stranger, other := openTicket(t, c)

	everything := []string{
		"private-support.tickets",
		fmt.Sprintf("private-support.tickets.%d", ticket.ID),
		fmt.Sprintf("private-support.portal.tickets.%d", ticket.ID),
		fmt.Sprintf("private-support.portal.clients.%d", client.ID),
		"private-support.texts",
		"private-agents.runs",
		"private-monitoring",
		"support.tickets",
		"private-nobody.defined.this",
	}

	if got, want := mayFollow(t, c, owner, everything...), []string{
		"private-support.tickets", fmt.Sprintf("private-support.tickets.%d", ticket.ID),
		"private-support.texts", "private-agents.runs", "private-monitoring",
	}; !slices.Equal(got, want) {
		t.Errorf("the owner may follow %v, want %v", got, want)
	}
	if got, want := mayFollow(t, c, viewer, everything...), []string{
		"private-support.tickets", fmt.Sprintf("private-support.tickets.%d", ticket.ID),
	}; !slices.Equal(got, want) {
		t.Errorf("someone who only views tickets may follow %v, want %v", got, want)
	}
	if got, want := mayFollow(t, c, contact, everything...), []string{
		fmt.Sprintf("private-support.portal.tickets.%d", ticket.ID), fmt.Sprintf("private-support.portal.clients.%d", client.ID),
	}; !slices.Equal(got, want) {
		t.Errorf("the client's contact may follow %v, want %v", got, want)
	}
	if got := mayFollow(t, c, stranger, everything...); len(got) != 0 {
		t.Errorf("another client's contact may follow %v", got)
	}
	if got := mayFollow(t, c, contact, fmt.Sprintf("private-support.portal.tickets.%d", other.ID)); len(got) != 0 {
		t.Errorf("a contact may follow another client's ticket: %v", got)
	}
}

func TestChatMessagesReachTheThreadAndItsMembersOnly(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	bob := tests.StaffWith(c, chat.UsePermission)
	outsider := tests.StaffWith(c, chat.UsePermission)

	c.ActingAs(owner).PostJSON("/chat", map[string]any{"title": "On-call", "user_ids": []int64{bob.ID}, "body": "Can you cover Saturday?"}).
		AssertRedirectContains("/chat/")
	thread := threadOf(t, c)
	path := fmt.Sprintf("/chat/%d", thread.ID)
	tests.Page(c.ActingAs(bob).Get(path).AssertOK(), "Chat/Show").
		AssertSee(liveListener(fmt.Sprintf("chat.threads.%d", thread.ID), "ThreadChanged")).
		AssertSee(liveListener(fmt.Sprintf("chat.users.%d", bob.ID), "ThreadChanged"))

	broadcasts := broadcasttest.New(c)
	c.ActingAs(bob).From(path).PostJSON(path+"/messages", map[string]string{"body": "Yes, I've got it."}).AssertRedirect(path)
	got := broadcastsOn(broadcasts, "ThreadChanged")
	for _, want := range []string{fmt.Sprintf("private-chat.threads.%d", thread.ID), fmt.Sprintf("private-chat.users.%d", owner.ID)} {
		if !slices.Contains(got, want) {
			t.Errorf("a message broadcast on %v, want %s", got, want)
		}
	}
	if slices.Contains(got, fmt.Sprintf("private-chat.users.%d", outsider.ID)) {
		t.Error("a message reached someone outside the thread")
	}

	threadChannel := fmt.Sprintf("private-chat.threads.%d", thread.ID)
	if got := mayFollow(t, c, outsider, threadChannel, fmt.Sprintf("private-chat.users.%d", bob.ID)); len(got) != 0 {
		t.Errorf("someone outside the thread may follow %v", got)
	}
	if got := mayFollow(t, c, bob, threadChannel); len(got) != 1 {
		t.Error("a member may not follow their own thread")
	}
}

func TestAnAgentRunUpdatesItsOpenPage(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	agent := agentWith(t, c, nil, nil, nil, nil)
	run := agents.AgentRun{AgentID: agent.ID, Trigger: agents.Manual, Status: agents.Queued, Input: "Check the backups"}
	if err := model.Create(c.Context(), &run); err != nil {
		t.Fatal(err)
	}

	tests.Page(c.ActingAs(owner).Get(fmt.Sprintf("/agent-runs/%d", run.ID)).AssertOK(), "Agents/Run").
		AssertSee(liveListener(fmt.Sprintf("agents.runs.%d", run.ID), "RunChanged"))
	c.ActingAs(owner).Get("/agents").AssertOK().AssertSee(liveListener("agents.runs", "RunChanged"))

	broadcasts := broadcasttest.New(c)
	if err := model.Update(c.Context(), &run, db.Values{"status": agents.Running}); err != nil {
		t.Fatal(err)
	}
	if got := broadcastsOn(broadcasts, "RunChanged"); !slices.Contains(got, fmt.Sprintf("private-agents.runs.%d", run.ID)) {
		t.Errorf("a run starting broadcast on %v", got)
	}
}

func TestTheSidebarFollowsBadgesThatChangeOnTheirOwn(t *testing.T) {
	c := tests.New(t)
	owner := tests.Owner(c)
	contact := tests.ContactOf(c, tests.Client(c))

	c.ActingAs(owner).Get("/").AssertOK().
		AssertSee(liveListener("support.texts", "TextsChanged")).
		AssertSee(liveListener(fmt.Sprintf("chat.users.%d", owner.ID), "ThreadChanged")).
		AssertSee(liveListener("backoffice.bank", "BankChanged")).
		AssertSee(liveListener("websites", "WebsitesChanged"))
	c.ActingAs(contact).Get("/portal").AssertOK().AssertDontSee(`"name":"support.texts"`).
		AssertDontSee(`"name":"backoffice.bank"`).AssertDontSee(`"name":"websites"`)
	if got := mayFollow(t, c, contact, "private-backoffice.bank", "private-websites"); len(got) != 0 {
		t.Errorf("a contact may follow %v", got)
	}
}

func TestOldBroadcastsArePruned(t *testing.T) {
	c := tests.New(t)
	if err := live.Store(c.Context(), support.TextsChanged{}); err != nil {
		t.Fatal(err)
	}
	old := date.Now(c.Context()).Add(-2 * time.Hour)
	if err := db.Table("live_events").Insert(c.Context(), db.Values{"channel": "private-support.texts", "event": "TextsChanged", "created_at": old}); err != nil {
		t.Fatal(err)
	}

	c.Command("live:prune").AssertSuccessful()

	if count, _ := db.Table("live_events").Count(c.Context()); count != 1 {
		t.Errorf("%d broadcasts left, want the recent one", count)
	}
}
