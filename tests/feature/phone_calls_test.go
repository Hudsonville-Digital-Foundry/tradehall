package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"tradehall/core/models"
	"tradehall/modules/support"
	"tradehall/tests"
)

// withAttendant is Twilio and Claude connected, with the attendant on and ringing (616) 555-0199
// at any hour.
func withAttendant(t *testing.T) *laraveltest.Client {
	t.Helper()
	c := tests.New(t, laraveltest.Env(map[string]string{
		"TWILIO_ACCOUNT_SID": twilioSID,
		"TWILIO_AUTH_TOKEN":  twilioToken,
		"TWILIO_FROM":        "(616) 555-0100",
		"ANTHROPIC_API_KEY":  "sk-ant-test",
	}))
	s, err := support.CurrentCallSettings(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Enabled, s.ForwardTo = true, "+16165550199"
	for i := range s.Hours {
		s.Hours[i] = support.CallWindow{Start: "00:00", End: "23:59"}
	}
	if err := support.SaveCallSettings(c.Context(), s); err != nil {
		t.Fatal(err)
	}

	return c
}

// fakeAttendant answers Claude with each decision in turn and keeps the requests.
type fakeAttendant struct {
	mu        sync.Mutex
	decisions []map[string]any
	requests  []map[string]any
	down      bool
}

func attendantSays(c *laraveltest.Client, decisions ...map[string]any) *fakeAttendant {
	f := &fakeAttendant{decisions: decisions}
	httpclienttest.New(c).Respond(claudeAPI, httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests = append(f.requests, req.Data())
		if f.down {
			return httpclienttest.JSON(map[string]any{"error": map[string]any{"message": "overloaded"}}).WithStatus(529)
		}
		next := map[string]any{"action": "end", "say": "Goodbye."}
		if len(f.decisions) > 0 {
			next, f.decisions = f.decisions[0], f.decisions[1:]
		}
		full := map[string]any{"say": "", "action": "ask", "caller_name": "", "business": "", "subject": "", "summary": "", "urgency": "normal", "reason": ""}
		for k, v := range next {
			full[k] = v
		}
		answer, _ := json.Marshal(full)
		return finished(string(answer))
	}))

	return f
}

func (f *fakeAttendant) system(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, _ := f.requests[i]["system"].(string)
	return s
}

var callCounter int

// placeCall rings the support number from a phone, as Twilio posts it, and returns the call's SID.
func placeCall(c *laraveltest.Client, from string, extra ...string) (string, *webtest.Response) {
	callCounter++
	sid := fmt.Sprintf("CA%032d", callCounter)
	form := url.Values{"CallSid": {sid}, "AccountSid": {twilioSID}, "From": {from}, "To": {twilioFrom}, "CallStatus": {"ringing"}}
	for i := 0; i+1 < len(extra); i += 2 {
		form.Set(extra[i], extra[i+1])
	}

	return sid, postVoice(c, "/support/twilio/voice", form)
}

func postVoice(c *laraveltest.Client, path string, form url.Values) *webtest.Response {
	signature := support.TwilioSignature(twilioToken, webhookURL(c, path), form)
	return c.WithHeader("X-Twilio-Signature", signature).Post(path, form)
}

func callBySID(t *testing.T, c *laraveltest.Client, sid string) support.PhoneCall {
	t.Helper()
	call, err := model.Query[support.PhoneCall]().WhereEq("call_sid", sid).First(c.Context())
	if err != nil {
		t.Fatal(err)
	}
	return call
}

// say posts what the caller said on the call and returns the TwiML answer.
func say(t *testing.T, c *laraveltest.Client, sid, said string) string {
	t.Helper()
	call := callBySID(t, c, sid)
	path := fmt.Sprintf("/support/twilio/voice/turn?call=%d", call.ID)
	res := postVoice(c, path, url.Values{"CallSid": {sid}, "SpeechResult": {said}})
	res.AssertOK()

	return res.Body
}

func TestAClientCallingIsGreetedByNameAndTheirRequestBecomesATicket(t *testing.T) {
	c := withAttendant(t)
	client := tests.Client(c)
	contact := textingContact(t, c, client, "Todd Baker", "616.555.0123")
	attendant := attendantSays(c, map[string]any{
		"action": "ticket", "say": "Got it. I've passed that along.", "caller_name": "Todd",
		"subject": "Front desk printer offline", "summary": "The front desk printer shows offline.", "urgency": "high",
	})

	sid, res := placeCall(c, "+16165550123", "StirVerstat", "TN-Validation-Passed-A")
	res.AssertOK()
	if body := res.Body; !strings.Contains(body, "Hi Todd") || !strings.Contains(body, `input="speech"`) {
		t.Fatalf("the greeting is %s", body)
	}

	twiml := say(t, c, sid, "The front desk printer says it's offline.")
	call := callBySID(t, c, sid)
	if call.Outcome != support.CallTicket || call.TicketID == nil || call.ContactID == nil || *call.ContactID != contact.ID {
		t.Fatalf("call %+v, want a ticket for Todd", call)
	}
	if !strings.Contains(twiml, fmt.Sprintf("Your ticket number is %d.", *call.TicketID)) || !strings.Contains(twiml, "<Hangup/>") {
		t.Errorf("the goodbye is %s", twiml)
	}
	ticket, _ := model.Find[support.Ticket](c.Context(), *call.TicketID)
	if ticket.Subject != "Front desk printer offline" || ticket.Priority != support.High || ticket.ClientID != client.ID {
		t.Errorf("ticket %+v", ticket)
	}
	reply, _ := model.Query[support.TicketReply]().WhereEq("ticket_id", ticket.ID).First(c.Context())
	if !strings.Contains(reply.Body, "Caller: The front desk printer says it's offline.") || !strings.Contains(reply.Body, "(616) 555-0123") {
		t.Errorf("the ticket says %q", reply.Body)
	}
	format, _ := attendant.requests[0]["output_config"].(map[string]any)["format"].(map[string]any)
	if format["type"] != "json_schema" || attendant.requests[0]["model"] != "claude-opus-5-5" {
		t.Errorf("Claude was asked %v", attendant.requests[0])
	}
	if system := attendant.system(0); !strings.Contains(system, "Todd Baker, a contact at the client") || !strings.Contains(system, "Forwarding is available right now") {
		t.Errorf("the attendant wasn't told who called: %s", system)
	}
}

func TestAnUnknownCallerWaitsForStaffToSayWhoTheyAre(t *testing.T) {
	c := withAttendant(t)
	client := tests.Client(c)
	attendantSays(c,
		map[string]any{"action": "ask", "say": "Thanks Jake. What can I help with?", "caller_name": "Jake Smith", "business": "Smith Insurance"},
		map[string]any{"action": "ticket", "say": "I've passed that on.", "subject": "Wants a quote for office Wi-Fi", "summary": "Jake at Smith Insurance wants Wi-Fi for a new office."},
	)

	sid, res := placeCall(c, "+15175550142")
	if !strings.Contains(res.Body, "Who am I speaking with") {
		t.Fatalf("the greeting is %s", res.Body)
	}
	if twiml := say(t, c, sid, "This is Jake Smith from Smith Insurance."); !strings.Contains(twiml, "What can I help with?") {
		t.Fatalf("the attendant said %s", twiml)
	}
	say(t, c, sid, "We're moving offices and need Wi-Fi.")

	call := callBySID(t, c, sid)
	if call.Outcome != support.CallTriage || call.ResolvedAt != nil || call.CallerName != "Jake Smith" || call.Business != "Smith Insurance" {
		t.Fatalf("call %+v, want it waiting in triage", call)
	}

	owner := tests.Owner(c)
	c.ActingAs(owner).Get("/support/calls").AssertOK()
	c.ActingAs(owner).Post(fmt.Sprintf("/support/calls/%d/assignment", call.ID), url.Values{"client_id": {fmt.Sprint(client.ID)}, "name": {"Jake Smith"}}).AssertRedirect("/support/calls")

	call = callBySID(t, c, sid)
	if call.Outcome != support.CallTicket || call.TicketID == nil {
		t.Fatalf("call %+v, want a ticket after assignment", call)
	}
	contact, err := model.Query[models.ClientContact]().WhereEq("client_id", client.ID).WhereEq("name", "Jake Smith").First(c.Context())
	if err != nil || contact.Phone == nil {
		t.Fatalf("contact %+v (%v), want the number saved", contact, err)
	}
}

func TestSpamCallsAreScreenedOutAndBlockedNumbersAreRefused(t *testing.T) {
	c := withAttendant(t)
	attendantSays(c, map[string]any{"action": "spam", "say": "No thanks. Goodbye.", "reason": "Google listing pitch."})

	sid, _ := placeCall(c, "+18005550111")
	twiml := say(t, c, sid, "This is an important message about your Google business listing.")
	if !strings.Contains(twiml, "<Hangup/>") {
		t.Fatalf("the attendant didn't hang up: %s", twiml)
	}
	if call := callBySID(t, c, sid); call.Outcome != support.CallSpam || call.Detail != "Google listing pitch." {
		t.Fatalf("call %+v, want spam", call)
	}

	c.ActingAs(tests.Owner(c)).Post("/support/blocked-numbers", url.Values{"phone": {"(800) 555-0111"}, "reason": {"Listing spam"}})
	sid, res := placeCall(c, "+18005550111")
	if !strings.Contains(res.Body, "<Reject") {
		t.Fatalf("a blocked number was answered: %s", res.Body)
	}
	if call := callBySID(t, c, sid); call.Outcome != support.CallBlocked {
		t.Errorf("call %+v, want blocked", call)
	}

	postText(c, "+18005550111", "Your listing is at risk")
	if text := lastText(t, c, support.Incoming); text.Outcome != support.Ignored || text.Detail != "The number is blocked." {
		t.Errorf("text %+v, want it set aside", text)
	}
}

func TestAnAutodialerIsRefusedAfterAFewCalls(t *testing.T) {
	c := withAttendant(t)
	attendantSays(c)
	for range 4 {
		placeCall(c, "+15175550100")
	}
	sid, res := placeCall(c, "+15175550100")
	if !strings.Contains(res.Body, "<Reject") {
		t.Fatalf("the fifth call in a few minutes was answered: %s", res.Body)
	}
	if call := callBySID(t, c, sid); call.Outcome != support.CallSpam {
		t.Errorf("call %+v, want spam", call)
	}
}

func TestForwardingRingsStaffWhoPressOneToTakeTheCall(t *testing.T) {
	c := withAttendant(t)
	client := tests.Client(c)
	textingContact(t, c, client, "Todd Baker", "616.555.0123")
	attendantSays(c, map[string]any{
		"action": "forward", "say": "One moment while I connect you.", "caller_name": "Todd", "business": "Craft",
		"subject": "Email is down", "summary": "Nobody at Craft can send email.", "urgency": "urgent",
	})

	sid, _ := placeCall(c, "+16165550123")
	twiml := say(t, c, sid, "Our email is down for the whole office.")
	call := callBySID(t, c, sid)
	if !strings.Contains(twiml, "<Dial") || !strings.Contains(twiml, "+16165550199") || !strings.Contains(twiml, fmt.Sprintf("whisper?call=%d", call.ID)) || !strings.Contains(twiml, `callerId="+16165550100"`) {
		t.Fatalf("the forward is %s", twiml)
	}

	whisper := postVoice(c, fmt.Sprintf("/support/twilio/voice/whisper?call=%d", call.ID), url.Values{"CallSid": {"CAchild"}, "ParentCallSid": {sid}})
	if body := whisper.Body; !strings.Contains(body, "Todd at Craft, about Email is down") || !strings.Contains(body, "Press 1") {
		t.Fatalf("the whisper is %s", body)
	}
	postVoice(c, fmt.Sprintf("/support/twilio/voice/accept?call=%d", call.ID), url.Values{"CallSid": {"CAchild"}, "ParentCallSid": {sid}, "Digits": {"1"}}).AssertOK()
	postVoice(c, fmt.Sprintf("/support/twilio/voice/dialed?call=%d", call.ID), url.Values{"CallSid": {sid}, "DialCallStatus": {"completed"}, "DialCallDuration": {"200"}}).AssertOK()

	if call := callBySID(t, c, sid); call.Outcome != support.CallForwarded || call.TicketID != nil {
		t.Errorf("call %+v, want forwarded with no ticket", call)
	}
}

func TestAForwardNobodyTakesBecomesATicket(t *testing.T) {
	c := withAttendant(t)
	client := tests.Client(c)
	textingContact(t, c, client, "Todd Baker", "616.555.0123")
	attendantSays(c, map[string]any{"action": "forward", "say": "Connecting you.", "subject": "Email is down", "urgency": "urgent"})

	sid, _ := placeCall(c, "+16165550123")
	say(t, c, sid, "Email is down.")
	call := callBySID(t, c, sid)
	res := postVoice(c, fmt.Sprintf("/support/twilio/voice/dialed?call=%d", call.ID), url.Values{"CallSid": {sid}, "DialCallStatus": {"no-answer"}})
	if body := res.Body; !strings.Contains(body, "nobody could pick up") || !strings.Contains(body, "Your ticket number is") {
		t.Fatalf("after no answer the caller heard %s", body)
	}
	if call := callBySID(t, c, sid); call.Outcome != support.CallTicket || call.TicketID == nil {
		t.Errorf("call %+v, want a ticket", call)
	}
}

func TestOutsideForwardingHoursTheAttendantCantRing(t *testing.T) {
	c := withAttendant(t)
	s, _ := support.CurrentCallSettings(c.Context())
	s.Hours = [7]support.CallWindow{}
	if err := support.SaveCallSettings(c.Context(), s); err != nil {
		t.Fatal(err)
	}
	if s.CanForward(date.Now(c.Context())) {
		t.Fatal("forwarding with no hours")
	}
	attendant := attendantSays(c, map[string]any{"action": "forward", "say": "Connecting you.", "subject": "Help"})

	sid, _ := placeCall(c, "+15175550142")
	twiml := say(t, c, sid, "I need someone now.")
	if strings.Contains(twiml, "<Dial") {
		t.Fatalf("it rang staff outside hours: %s", twiml)
	}
	if !strings.Contains(attendant.system(0), "Forwarding is not available right now") {
		t.Errorf("the attendant wasn't told: %s", attendant.system(0))
	}
}

func TestWhenClaudeIsDownTheCallStillReachesSomeone(t *testing.T) {
	c := withAttendant(t)
	attendant := attendantSays(c)
	attendant.down = true

	sid, _ := placeCall(c, "+15175550142")
	if twiml := say(t, c, sid, "Hi, I need help with my website."); !strings.Contains(twiml, "<Dial") {
		t.Fatalf("with Claude down and forwarding on, the caller heard %s", twiml)
	}
}

func TestACallerWhoHangsUpMidCallStillLeavesTheirRequest(t *testing.T) {
	c := withAttendant(t)
	attendantSays(c, map[string]any{"action": "ask", "say": "Which computer?", "summary": "A laptop won't start.", "subject": "Laptop won't start"})

	sid, _ := placeCall(c, "+15175550142")
	say(t, c, sid, "My laptop won't start.")
	postVoice(c, "/support/twilio/voice/status", url.Values{"CallSid": {sid}, "CallStatus": {"completed"}, "CallDuration": {"41"}}).AssertNoContent()

	call := callBySID(t, c, sid)
	if call.Outcome != support.CallTriage || call.Seconds != 41 || !strings.Contains(call.Summary, "hung up") {
		t.Errorf("call %+v, want it waiting with the hang-up noted", call)
	}

	sid, _ = placeCall(c, "+15175550143")
	postVoice(c, "/support/twilio/voice/status", url.Values{"CallSid": {sid}, "CallStatus": {"completed"}, "CallDuration": {"3"}}).AssertNoContent()
	if call := callBySID(t, c, sid); call.Outcome != support.CallEnded {
		t.Errorf("a silent hang-up is %+v, want ended", call)
	}
}

func TestVoiceWebhooksNeedTwiliosSignature(t *testing.T) {
	c := withAttendant(t)
	c.WithHeader("X-Twilio-Signature", "forged").Post("/support/twilio/voice", url.Values{"CallSid": {"CA1"}, "From": {"+15175550142"}}).AssertStatus(http.StatusForbidden)
}

func TestTurningTheAttendantOnPointsTheNumbersCallsAtIt(t *testing.T) {
	c := withTwilio(t)
	var mu sync.Mutex
	var updates []url.Values
	httpclienttest.New(c).PreventStrayRequests().
		Respond("api.twilio.com/2010-04-01/Accounts/*/IncomingPhoneNumbers/PN1.json", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			if req.Method == http.MethodPost {
				form, _ := url.ParseQuery(string(req.Body))
				mu.Lock()
				updates = append(updates, form)
				mu.Unlock()
			}
			return httpclienttest.JSON(map[string]any{"sid": "PN1", "voice_url": "https://demo.twilio.com/welcome/voice/"})
		})).
		Respond("api.twilio.com/2010-04-01/Accounts/*/IncomingPhoneNumbers.json*", httpclienttest.JSON(map[string]any{
			"incoming_phone_numbers": []map[string]any{{"sid": "PN1", "sms_url": ""}},
		}))

	form := url.Values{"enabled": {"true"}, "name": {"Sam"}, "voice": {"Polly.Joanna-Neural"}, "timezone": {"America/Detroit"}, "model": {"claude-haiku-5-5"}, "forward_to": {"616-555-0199"}}
	owner := tests.Owner(c)
	c.ActingAs(owner).Put("/settings/calls", form).AssertRedirect("/settings/calls")

	s, _ := support.CurrentCallSettings(c.Context())
	if !s.Enabled || s.ForwardTo != "+16165550199" || s.PreviousVoiceURL != "https://demo.twilio.com/welcome/voice/" || s.Model != "claude-haiku-5-5" {
		t.Fatalf("settings %+v", s)
	}
	if len(updates) != 1 || updates[0].Get("VoiceUrl") != webhookURL(c, "/support/twilio/voice") || updates[0].Get("StatusCallback") != webhookURL(c, "/support/twilio/voice/status") {
		t.Fatalf("Twilio got %v", updates)
	}

	form.Set("enabled", "false")
	c.ActingAs(owner).Put("/settings/calls", form).AssertRedirect("/settings/calls")
	if len(updates) != 2 || updates[1].Get("VoiceUrl") != "https://demo.twilio.com/welcome/voice/" {
		t.Errorf("turning it off sent %v", updates)
	}
}

func TestCallingBackRingsStaffFirstThenTheClientFromTheSupportNumber(t *testing.T) {
	c := withAttendant(t)
	client := tests.Client(c)
	contact := textingContact(t, c, client, "Todd Baker", "616.555.0123")
	var placed url.Values
	httpclienttest.New(c).Respond("api.twilio.com/2010-04-01/Accounts/*/Calls.json", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		placed, _ = url.ParseQuery(string(req.Body))
		return httpclienttest.JSON(map[string]any{"sid": "CAout1", "status": "queued"}).WithStatus(http.StatusCreated)
	}))

	c.ActingAs(tests.Owner(c)).Post("/support/calls", url.Values{"phone": {"+16165550123"}, "contact_id": {fmt.Sprint(contact.ID)}})
	if placed.Get("To") != "+16165550199" || placed.Get("From") != twilioFrom {
		t.Fatalf("Twilio was asked to call %v", placed)
	}
	call := callBySID(t, c, "CAout1")
	if call.Direction != support.Outgoing || call.Outcome != support.CallOutgoing || call.CallerName != "Todd Baker" {
		t.Fatalf("call %+v", call)
	}

	bridge := postVoice(c, fmt.Sprintf("/support/twilio/voice/bridge?call=%d", call.ID), url.Values{"CallSid": {"CAout1"}})
	if body := bridge.Body; !strings.Contains(body, "Calling Todd Baker") || !strings.Contains(body, "<Number>+16165550123</Number>") || !strings.Contains(body, `callerId="+16165550100"`) {
		t.Errorf("the bridge is %s", body)
	}
}

func TestStaffCanTextAContactOutsideATicketAndTheReplyStaysInTheConversation(t *testing.T) {
	c := withTwilio(t)
	twilio := newFakeTwilio(c)
	client := tests.Client(c)
	contact := textingContact(t, c, client, "Todd Baker", "616.555.0123")
	owner := tests.Owner(c)

	c.ActingAs(owner).Post(fmt.Sprintf("/clients/%d/texts", client.ID), url.Values{"contact_id": {fmt.Sprint(contact.ID)}, "body": {"Your new laptop arrived. Want it Tuesday?"}}).
		AssertRedirect(fmt.Sprintf("/clients/%d/messages?thread=t%d", client.ID, contact.ID))
	sent := twilio.texts()
	if len(sent) != 1 || !strings.HasSuffix(sent[0].Get("Body"), "Want it Tuesday? Reply STOP to opt out.") {
		t.Fatalf("texted %v", sent)
	}

	postText(c, "+16165550123", "Tuesday works")
	reply := lastText(t, c, support.Incoming)
	if reply.Outcome != support.Conversed || reply.TicketID != nil || reply.ResolvedAt != nil {
		t.Fatalf("reply %+v, want it in the conversation, unread", reply)
	}
	if n, _ := model.Query[support.Ticket]().WhereEq("client_id", client.ID).Count(c.Context()); n != 0 {
		t.Errorf("%d tickets opened, want none", n)
	}

	c.ActingAs(owner).Get(fmt.Sprintf("/clients/%d/messages?thread=t%d", client.ID, contact.ID)).AssertOK()
	if read, _ := model.Find[support.TextMessage](c.Context(), reply.ID); read.ResolvedAt == nil {
		t.Error("opening the tab didn't mark the reply read")
	}

	c.ActingAs(owner).Post(fmt.Sprintf("/clients/%d/texts/%d/ticket", client.ID, reply.ID), url.Values{}).AssertRedirectContains("/tickets/")
	if made, _ := model.Find[support.TextMessage](c.Context(), reply.ID); made.TicketID == nil || made.Outcome != support.Opened {
		t.Errorf("text %+v, want it on a ticket", made)
	}
}

func TestSpamTextsFromUnknownNumbersAreSetAside(t *testing.T) {
	c := withAttendant(t)
	newFakeTwilio(c).api.Respond(claudeAPI, httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
		text, _ := json.Marshal(req.Data()["messages"])
		spam := strings.Contains(string(text), "USPS")
		answer, _ := json.Marshal(map[string]any{"spam": spam, "reason": "Fake delivery notice"})
		return finished(string(answer))
	}))

	postText(c, "+15175550190", "USPS: your package is held. Pay the fee at usps-redelivery.example")
	if text := lastText(t, c, support.Incoming); text.Outcome != support.Ignored || !strings.Contains(text.Detail, "Screened out as spam") {
		t.Errorf("text %+v, want it screened out", text)
	}
	postText(c, "+15175550191", "Hi, I got your number from Dana. Do you fix office printers?")
	if text := lastText(t, c, support.Incoming); text.Outcome != support.Triage {
		t.Errorf("text %+v, want it waiting for staff", text)
	}
}

func TestCallToolsBlockNumbersAndListCalls(t *testing.T) {
	c := withAttendant(t)
	attendantSays(c, map[string]any{"action": "spam", "say": "Goodbye.", "reason": "Robocall"})
	sid, _ := placeCall(c, "+18005550112")
	say(t, c, sid, "Press one to lower your rate.")

	owner := tests.Owner(c)
	listed := runTool(t, c, owner, "support_list_calls", map[string]any{})
	if !strings.Contains(listed, "Robocall") {
		t.Fatalf("support_list_calls gave %s", listed)
	}
	runTool(t, c, owner, "support_block_number", map[string]any{"phone": "800-555-0112", "reason": "Robocalls"})
	if blocked, _ := support.IsBlocked(c.Context(), "+18005550112"); !blocked {
		t.Error("support_block_number didn't block the number")
	}
	runTool(t, c, owner, "support_unblock_number", map[string]any{"phone": "(800) 555-0112"})
	if blocked, _ := support.IsBlocked(c.Context(), "+18005550112"); blocked {
		t.Error("support_unblock_number didn't unblock the number")
	}
}

func setPasscode(t *testing.T, c *laraveltest.Client, user *models.User, code string) *webtest.Response {
	t.Helper()
	return c.ActingAs(user).Put("/settings/profile", url.Values{"name": {user.Name}, "email": {user.Email}, "call_passcode": {code}})
}

func TestStaffSetTheirOwnPhonePasscodeInTheirProfile(t *testing.T) {
	c := withAttendant(t)
	owner := tests.Owner(c)
	setPasscode(t, c, owner, "12").AssertInvalid("call_passcode")
	setPasscode(t, c, owner, "2468").AssertRedirect("/settings/profile")
	if found, err := models.StaffForCallPasscode(c.Context(), "2468"); err != nil || found == nil || found.ID != owner.ID {
		t.Fatalf("passcode 2468 finds %v, %v", found, err)
	}

	other := tests.StaffWith(c)
	setPasscode(t, c, other, "2468").AssertInvalid("call_passcode")

	setPasscode(t, c, owner, "").AssertRedirect("/settings/profile")
	if found, _ := models.StaffForCallPasscode(c.Context(), "2468"); found == nil {
		t.Fatal("a blank passcode should keep the one set")
	}
	c.ActingAs(owner).Put("/settings/profile", url.Values{"name": {owner.Name}, "email": {owner.Email}, "remove_call_passcode": {"true"}}).AssertRedirect("/settings/profile")
	if found, _ := models.StaffForCallPasscode(c.Context(), "2468"); found != nil {
		t.Fatal("the passcode should be removed")
	}
}

func TestOncePasscodesAreSetStaffEnterTheirsToTakeAForwardedCall(t *testing.T) {
	c := withAttendant(t)
	owner := tests.Owner(c)
	setPasscode(t, c, owner, "2468").AssertRedirect("/settings/profile")
	textingContact(t, c, tests.Client(c), "Todd Baker", "616.555.0123")
	attendantSays(c, map[string]any{
		"action": "forward", "say": "One moment.", "caller_name": "Todd", "business": "Craft",
		"subject": "Email is down", "summary": "Email is down.", "urgency": "urgent",
	})
	sid, _ := placeCall(c, "+16165550123")
	say(t, c, sid, "Our email is down.")
	call := callBySID(t, c, sid)
	leg := func(path string, digits string) string {
		return postVoice(c, fmt.Sprintf("%s?call=%d", path, call.ID), url.Values{"CallSid": {"CAchild"}, "ParentCallSid": {sid}, "Digits": {digits}}).Body
	}

	whisper := postVoice(c, fmt.Sprintf("/support/twilio/voice/whisper?call=%d", call.ID), url.Values{"CallSid": {"CAchild"}, "ParentCallSid": {sid}}).Body
	if !strings.Contains(whisper, "Enter your passcode") || !strings.Contains(whisper, `finishOnKey="#"`) || strings.Contains(whisper, "Press 1") {
		t.Fatalf("the whisper is %s", whisper)
	}
	if body := leg("/support/twilio/voice/accept", "1"); !strings.Contains(body, "Try again") || !strings.Contains(body, "retry=1") {
		t.Fatalf("pressing 1 got %s", body)
	}
	if body := leg("/support/twilio/voice/accept", "9999"); !strings.Contains(body, "<Hangup") {
		t.Fatalf("a second wrong passcode got %s", body)
	}
	if call := callBySID(t, c, sid); call.Status == "accepted" {
		t.Fatal("a wrong passcode took the call")
	}

	leg("/support/twilio/voice/accept", "2468")
	postVoice(c, fmt.Sprintf("/support/twilio/voice/dialed?call=%d", call.ID), url.Values{"CallSid": {sid}, "DialCallStatus": {"completed"}, "DialCallDuration": {"200"}}).AssertOK()
	call = callBySID(t, c, sid)
	if call.Outcome != support.CallForwarded || call.UserID == nil || *call.UserID != owner.ID || !strings.Contains(call.Detail, "Taken by "+owner.Name) {
		t.Errorf("call %+v, want forwarded and taken by the owner", call)
	}
}

func TestACallBackWaitsForThePasscodeOfWhoeverStartedIt(t *testing.T) {
	c := withAttendant(t)
	owner := tests.Owner(c)
	setPasscode(t, c, owner, "2468").AssertRedirect("/settings/profile")
	contact := textingContact(t, c, tests.Client(c), "Todd Baker", "616.555.0123")
	httpclienttest.New(c).Respond("api.twilio.com/2010-04-01/Accounts/*/Calls.json", httpclienttest.JSON(map[string]any{"sid": "CAout1", "status": "queued"}).WithStatus(http.StatusCreated))
	c.ActingAs(owner).Post("/support/calls", url.Values{"phone": {"+16165550123"}, "contact_id": {fmt.Sprint(contact.ID)}})
	call := callBySID(t, c, "CAout1")
	bridge := func(query string, digits string) string {
		return postVoice(c, fmt.Sprintf("/support/twilio/voice/bridge?call=%d%s", call.ID, query), url.Values{"CallSid": {"CAout1"}, "Digits": {digits}}).Body
	}

	if body := bridge("", ""); !strings.Contains(body, "enter your passcode") || strings.Contains(body, "<Dial") {
		t.Fatalf("the bridge is %s", body)
	}
	if body := bridge("&entered=1", "1111"); !strings.Contains(body, "Try again") || strings.Contains(body, "<Dial") {
		t.Fatalf("a wrong passcode got %s", body)
	}
	if body := bridge("&entered=1&retry=1", "1111"); !strings.Contains(body, "cancelled") || strings.Contains(body, "<Dial") {
		t.Fatalf("a second wrong passcode got %s", body)
	}
	if body := bridge("&entered=1", "2468"); !strings.Contains(body, "<Number>+16165550123</Number>") {
		t.Fatalf("the right passcode got %s", body)
	}
}

func TestTheTextsInboxShowsOneThreadPerNumberToReadAndReplyTo(t *testing.T) {
	c := withTwilio(t)
	twilio := newFakeTwilio(c)
	client := tests.Client(c)
	contact := textingContact(t, c, client, "Todd Baker", "616.555.0123")
	owner := tests.Owner(c)

	c.ActingAs(owner).Post("/support/texts", url.Values{"contact_id": {fmt.Sprint(contact.ID)}, "body": {"Your laptop arrived."}}).
		AssertRedirect("/support/texts?number=%2B16165550123")
	if len(twilio.texts()) != 1 {
		t.Fatalf("texted %v", twilio.texts())
	}
	postText(c, "+16165550123", "Great, bring it Tuesday")
	reply := lastText(t, c, support.Incoming)
	postText(c, "+16165550777", "Who is this?")

	res := c.ActingAs(owner).Get("/support/texts").AssertOK()
	tests.Page(res, "Support/Texts")
	body := res.Body
	if !strings.Contains(body, `"waiting":true`) || !strings.Contains(body, "Who is this?") {
		t.Fatalf("the newest thread, the unknown number, should be open and waiting: %s", body)
	}
	if read, _ := model.Find[support.TextMessage](c.Context(), reply.ID); read.ResolvedAt != nil {
		t.Fatal("Todd's reply was marked read before his thread was opened")
	}

	res = c.ActingAs(owner).Get("/support/texts?number=%2B16165550123").AssertOK()
	if !strings.Contains(res.Body, "Great, bring it Tuesday") || !strings.Contains(res.Body, "Your laptop arrived.") {
		t.Fatalf("Todd's thread is %s", res.Body)
	}
	if read, _ := model.Find[support.TextMessage](c.Context(), reply.ID); read.ResolvedAt == nil {
		t.Error("opening Todd's thread didn't mark his reply read")
	}
}
