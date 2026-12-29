package feature_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"tradehall/core"
	"tradehall/tests"
)

// toolsFor says which AI tool does what each staff route does, so Claude and the agents can do
// anything staff can. Every staff route that changes something needs an entry here, or one in
// withoutTools saying why it has none. A new route that has neither fails
// TestEveryStaffActionHasATool: write its tool (docs/modules.md, "Tools for AI agents and MCP
// clients") and add it here.
var toolsFor = map[string][]string{
	"POST /clients":                                        {"clients_create"},
	"PUT /clients/{client}":                                {"clients_update"},
	"PUT /clients/{client}/staff":                          {"clients_assign_staff"},
	"POST /clients/{client}/archive":                       {"clients_archive"},
	"DELETE /clients/{client}/archive":                     {"clients_restore"},
	"POST /clients/{client}/contacts":                      {"clients_add_contact"},
	"PUT /clients/{client}/contacts/{contact}":             {"clients_update_contact"},
	"DELETE /clients/{client}/contacts/{contact}":          {"clients_remove_contact"},
	"POST /clients/{client}/contacts/{contact}/invitation": {"clients_invite_contact"},
	"PUT /custom-fields/{entity}/{record}":                 {"custom_fields_set"},

	"POST /agreements":                                       {"agreements_create"},
	"PUT /agreements/{agreement}":                            {"agreements_set_quantity"},
	"POST /agreements/{agreement}/ending":                    {"agreements_end"},
	"POST /checkups":                                         {"assessments_create"},
	"PUT /checkups/{assessment}/answers/{key}":               {"assessments_answer"},
	"POST /checkups/{assessment}/completion":                 {"assessments_complete"},
	"POST /checkups/{assessment}/sharing":                    {"assessments_share"},
	"POST /checkups/{assessment}/proposal":                   {"assessments_draft_proposal"},
	"POST /automation-drafts":                                {"automations_propose"},
	"POST /automations/{automation}/test-runs":               {"automations_test_script"},
	"DELETE /appointments/{appointment}":                     {"booking_cancel"},
	"POST /contracts":                                        {"contracts_draft"},
	"PUT /contracts/{contract}":                              {"contracts_update"},
	"POST /contracts/{contract}/send":                        {"contracts_send"},
	"POST /contracts/{contract}/withdraw":                    {"contracts_withdraw"},
	"PUT /domains/{domain}":                                  {"domains_assign", "domains_set_billing"},
	"POST /domain-syncs":                                     {"domains_sync"},
	"POST /domains/{domain}/exclusion":                       {"domains_exclude"},
	"DELETE /domains/{domain}/exclusion":                     {"domains_include"},
	"POST /assets":                                           {"assets_create"},
	"POST /backoffice/costs":                                 {"backoffice_create_cost"},
	"PUT /backoffice/costs/{cost}":                           {"backoffice_update_cost"},
	"POST /backoffice/imports":                               {"backoffice_import_costs"},
	"POST /backoffice/accounts":                              {"backoffice_create_account"},
	"PUT /backoffice/accounts/{account}":                     {"backoffice_update_account"},
	"POST /backoffice/bank/syncs":                            {"backoffice_sync_bank"},
	"POST /backoffice/bank/reviews":                          {"backoffice_review_bank_transactions"},
	"DELETE /backoffice/bank/rules/{rule}":                   {"backoffice_delete_bank_rule"},
	"PUT /assets/{asset}":                                    {"assets_update"},
	"POST /assets/imports":                                   {"assets_import"},
	"POST /assets/sites":                                     {"assets_create_site"},
	"PUT /assets/sites/{site}":                               {"assets_update_site"},
	"POST /reports":                                          {"reports_generate"},
	"PUT /reports/options":                                   {"reports_set_options"},
	"PUT /reports/{report}":                                  {"reports_update"},
	"POST /reports/{report}/sends":                           {"reports_send"},
	"POST /m365":                                             {"m365_create"},
	"PUT /m365/{tenant}":                                     {"m365_update"},
	"POST /m365/{tenant}/syncs":                              {"m365_sync"},
	"POST /m365/{tenant}/subscriptions":                      {"m365_add_subscription"},
	"PUT /m365/{tenant}/subscriptions/{subscription}":        {"m365_update_subscription"},
	"POST /1password":                                        {"onepassword_create"},
	"PUT /1password/{account}":                               {"onepassword_update"},
	"POST /1password/{account}/syncs":                        {"onepassword_sync"},
	"POST /workspace":                                        {"workspace_create"},
	"PUT /workspace/{customer}":                              {"workspace_update"},
	"POST /workspace/{customer}/syncs":                       {"workspace_sync"},
	"POST /workspace/{customer}/subscriptions":               {"workspace_add_subscription"},
	"PUT /workspace/{customer}/subscriptions/{subscription}": {"workspace_update_subscription"},
	"POST /shopify":                                          {"shopify_create"},
	"PUT /shopify/{store}":                                   {"shopify_update"},
	"POST /shopify/{store}/syncs":                            {"shopify_sync"},
	"POST /shopify/{store}/shares":                           {"shopify_calculate_share"},
	"PUT /shopify/shares/{share}":                            {"shopify_approve_share", "shopify_skip_share"},
	"POST /websites":                                         {"websites_create"},
	"PUT /websites/{website}":                                {"websites_update"},
	"POST /websites/{website}/checks":                        {"websites_check"},
	"POST /website-changes":                                  {"websites_request_change"},
	"POST /website-changes/{change}/hours":                   {"websites_plan_change"},
	"POST /website-changes/{change}/quote":                   {"websites_quote_change"},
	"POST /website-changes/{change}/time":                    {"websites_log_change_time"},
	"POST /website-changes/{change}/preview":                 {"websites_share_preview"},
	"POST /website-changes/{change}/live":                    {"websites_publish_change"},
	"POST /website-changes/{change}/comments":                {"websites_comment_change"},
	"POST /website-changes/{change}/cancel":                  {"websites_cancel_change"},
	"PUT /websites/{website}/umami":                          {"umami_link"},
	"POST /websites/{website}/umami":                         {"umami_create_site"},
	"DELETE /websites/{website}/umami":                       {"umami_unlink"},
	"PUT /websites/{website}/bugsink":                        {"bugsink_link"},
	"POST /websites/{website}/bugsink":                       {"bugsink_create_project"},
	"DELETE /websites/{website}/bugsink":                     {"bugsink_unlink"},
	"POST /forms":                                            {"forms_create"},
	"PUT /forms/{form}":                                      {"forms_update"},
	"POST /form-requests":                                    {"forms_send"},
	"POST /form-requests/{request}/reopening":                {"forms_reopen_request"},
	"POST /form-requests/{request}/link":                     {"forms_create_link"},
	"DELETE /form-requests/{request}/link":                   {"forms_revoke_link"},
	"POST /form-requests/{request}/link/texts":               {"forms_text_link"},
	"POST /invoices":                                         {"invoicing_create_invoice"},
	"POST /clients/{client}/invoices":                        {"invoicing_invoice_unbilled", "invoicing_create_invoice", "invoicing_import_invoice"},
	"POST /invoices/{invoice}/payments":                      {"invoicing_record_payment"},
	"POST /invoices/{invoice}/void":                          {"invoicing_void_invoice"},
	"POST /clients/{client}/recurring":                       {"invoicing_create_recurring"},
	"DELETE /recurring/{recurring_invoice}":                  {"invoicing_stop_recurring"},
	"POST /quotes":                                           {"invoicing_send_quote"},
	"POST /quotes/{quote}/withdraw":                          {"invoicing_withdraw_quote"},
	"PUT /security/reports/{report}":                         {"security_update"},
	"POST /security/reports/{report}/notes":                  {"security_add_note"},
	"POST /leads":                                            {"leads_create"},
	"PUT /leads/{lead}":                                      {"leads_update"},
	"POST /leads/{lead}/stage":                               {"leads_move"},
	"POST /leads/{lead}/notes":                               {"leads_add_note"},
	"POST /leads/{lead}/conversion":                          {"leads_convert"},
	"POST /referral-partners":                                {"leads_add_partner"},
	"PUT /referral-partners/{partner}":                       {"leads_update_partner"},
	"POST /projects":                                         {"projects_create"},
	"PATCH /projects/{project}":                              {"projects_update"},
	"PUT /projects/{project}/portal":                         {"projects_update"},
	"POST /projects/{project}/comments":                      {"projects_add_comment"},
	"POST /projects/{project}/tasks":                         {"projects_add_task"},
	"PATCH /tasks/{task}":                                    {"projects_move_task"},
	"POST /projects/{project}/milestones":                    {"projects_add_milestone"},
	"POST /milestones/{milestone}/completion":                {"projects_complete_milestone"},
	"POST /proposals":                                        {"proposals_draft"},
	"PUT /proposals/{proposal}":                              {"proposals_update"},
	"POST /proposals/{proposal}/send":                        {"proposals_send"},
	"POST /proposals/{proposal}/withdraw":                    {"proposals_withdraw"},
	"POST /tickets":                                          {"support_open_ticket"},
	"PATCH /tickets/{ticket}":                                {"support_update_ticket"},
	"PUT /tickets/{ticket}/channel":                          {"support_set_channel"},
	"POST /tickets/{ticket}/replies":                         {"support_reply"},
	"POST /support/texts/{text}/assignment":                  {"support_assign_text"},
	"POST /support/texts/{text}/dismissal":                   {"support_dismiss_text"},
	"POST /support/calls":                                    {"support_call_back"},
	"POST /support/calls/{call}/assignment":                  {"support_assign_call"},
	"POST /support/calls/{call}/dismissal":                   {"support_dismiss_call"},
	"POST /support/blocked-numbers":                          {"support_block_number"},
	"DELETE /support/blocked-numbers/{block}":                {"support_unblock_number"},
	"POST /clients/{client}/texts":                           {"support_send_text"},
	"POST /support/texts":                                    {"support_send_text"},
	"POST /clients/{client}/texts/{text}/ticket":             {"support_open_ticket_from_text"},
	"POST /clients/{client}/messages":                        {"support_send_message"},
	"POST /clients/{client}/messages/{thread}/replies":       {"support_reply_email"},
	"POST /clients/{client}/messages/{thread}/ticket":        {"support_open_ticket_from_email"},
	"POST /clients/{client}/time":                            {"timesheets_log_time"},
}

// withoutTools are staff routes that deliberately have no tool, and why. Keep this short: a
// person should be able to ask Claude for anything they do in a day's work.
var withoutTools = map[string]string{
	"DELETE /checkups/{assessment}":                             "Deleting stays with a person in the UI.",
	"DELETE /checkups/{assessment}/completion":                  "Reopening a finished checkup is a correction a person makes.",
	"POST /checkups/{assessment}/photos":                        "Photos come from the tech's phone camera.",
	"DELETE /checkups/{assessment}/photos/{photo}":              "Photos come from the tech's phone camera.",
	"DELETE /checkups/{assessment}/sharing":                     "Taking a report out of the portal is a correction a person makes.",
	"DELETE /contracts/{contract}":                              "Deleting stays with a person in the UI.",
	"POST /contract-templates":                                  "Templates are the owner's own wording, written in the editor.",
	"PUT /contract-templates/{template}":                        "Templates are the owner's own wording, written in the editor.",
	"DELETE /contract-templates/{template}":                     "Deleting stays with a person in the UI.",
	"DELETE /forms/{form}":                                      "Deleting stays with a person in the UI.",
	"DELETE /form-requests/{request}":                           "Deleting stays with a person in the UI.",
	"DELETE /domains/{domain}":                                  "Deleting stays with a person in the UI.",
	"DELETE /assets/{asset}":                                    "Deleting stays with a person in the UI.",
	"DELETE /assets/sites/{site}":                               "Deleting stays with a person in the UI.",
	"DELETE /backoffice/costs/{cost}":                           "Deleting stays with a person in the UI; tools set status to cut.",
	"DELETE /backoffice/accounts/{account}":                     "Deleting stays with a person in the UI.",
	"POST /backoffice/bank/sessions":                            "Linking a bank needs a person to sign in to the bank in the browser.",
	"POST /backoffice/bank/accounts":                            "Finishes the browser's bank sign-in; there is no session without it.",
	"DELETE /backoffice/bank/accounts/{account}":                "Disconnecting a bank stays with a person in the UI.",
	"DELETE /reports/{report}":                                  "Deleting stays with a person in the UI.",
	"DELETE /m365/{tenant}":                                     "Deleting stays with a person in the UI.",
	"DELETE /m365/{tenant}/subscriptions/{subscription}":        "Deleting stays with a person in the UI.",
	"DELETE /1password/{account}":                               "Deleting stays with a person in the UI.",
	"DELETE /workspace/{customer}":                              "Deleting stays with a person in the UI.",
	"DELETE /workspace/{customer}/subscriptions/{subscription}": "Deleting stays with a person in the UI.",
	"DELETE /shopify/{store}":                                   "Deleting stays with a person in the UI.",
	"DELETE /websites/{website}":                                "Deleting stays with a person in the UI.",
	"DELETE /security/reports/{report}":                         "Deleting stays with a person in the UI.",
	"DELETE /leads/{lead}":                                      "Deleting stays with a person in the UI.",
	"DELETE /referral-partners/{partner}":                       "Deleting stays with a person in the UI.",
	"DELETE /proposals/{proposal}":                              "Deleting stays with a person in the UI.",
	"POST /agents":                                              "Agents are set up by a person, who decides what they may do.",
	"PUT /agents/{agent}":                                       "Agents are set up by a person, who decides what they may do.",
	"POST /agents/{agent}/runs":                                 "Agents run from their own triggers or a person's click.",
	"PUT /agents/budget":                                        "A person sets the Claude budget; an agent mustn't raise its own spending limit.",
	"POST /agents/actions/{action}/decision":                    "Approving an agent's action is the person's check on it.",
	"POST /automations":                                         "Automations go live through a person; tools propose them as drafts.",
	"PUT /automations/{automation}":                             "Automations go live through a person; tools propose them as drafts.",
	"PUT /automations/{automation}/status":                      "Automations go live through a person; tools propose them as drafts.",
	"PUT /automations/{automation}/live-version":                "Automations go live through a person; tools propose them as drafts.",
	"POST /automation-drafts/{draft}/decision":                  "Accepting a proposed automation is the person's check on it.",
	"POST /chat":                                        "Chat is where people talk to agents, not something they drive.",
	"POST /chat/{thread}/messages":                      "Chat is where people talk to agents, not something they drive.",
	"POST /chat/{thread}/members":                       "Chat is where people talk to agents, not something they drive.",
	"DELETE /chat/{thread}/members/{user}":              "Chat is where people talk to agents, not something they drive.",
	"POST /chat/{thread}/approvals/{action}":            "Approving an agent's action is the person's check on it.",
	"PUT /impersonation":                                "Viewing the portal as a contact is for a person checking what they see; impersonations_list reads the record of it.",
	"DELETE /impersonation":                             "Viewing the portal as a contact is for a person checking what they see; impersonations_list reads the record of it.",
	"POST /oauth/authorize":                             "Connecting an MCP client is the person's own consent.",
	"POST /monitoring/failed-jobs/retries":              "Operating the server stays with the owner.",
	"POST /monitoring/failed-jobs/{job}/retries":        "Operating the server stays with the owner.",
	"DELETE /monitoring/failed-jobs/{job}":              "Operating the server stays with the owner.",
	"DELETE /monitoring/queued-jobs/{job}":              "Operating the server stays with the owner.",
	"POST /monitoring/runs/{source}/{run}/retries":      "Operating the server stays with the owner.",
	"POST /monitoring/runs/{source}/{run}/cancellation": "Operating the server stays with the owner.",
}

// staffAction is a route a signed-in staff member uses to change something. Settings pages, the
// client portal, and a person's own session (pins, tour, dashboard layout, logout) aren't business work.
func staffAction(method, uri string, middleware []string) bool {
	if method == "GET" || method == "HEAD" || !slices.ContainsFunc(middleware, func(m string) bool { return strings.HasSuffix(m, "auth.Authenticate") }) {
		return false
	}
	for _, prefix := range []string{"/settings/", "/portal/", "/logout", "/pins", "/tour", "/dashboard/layout", "/sidebar/layout"} {
		if strings.HasPrefix(uri, prefix) {
			return false
		}
	}

	return true
}

func TestEveryStaffActionHasATool(t *testing.T) {
	c := tests.New(t)
	res := c.Command("route:list --json").AssertSuccessful()
	var routes []struct {
		Methods    []string `json:"methods"`
		URI        string   `json:"uri"`
		Middleware []string `json:"middleware"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &routes); err != nil {
		t.Fatal(err)
	}

	registry := core.RegistryFrom(c.Context())
	seen := map[string]bool{}
	for _, route := range routes {
		for _, method := range route.Methods {
			if !staffAction(method, route.URI, route.Middleware) {
				continue
			}
			key := method + " " + route.URI
			seen[key] = true
			names, covered := toolsFor[key]
			if _, exempt := withoutTools[key]; !covered && !exempt {
				t.Errorf("%s has no AI tool. Add one, then list it in toolsFor in tests/feature/tool_coverage_test.go "+
					"(or say why it has none in withoutTools).", key)
			}
			for _, name := range names {
				if _, ok := registry.Tool(name); !ok {
					t.Errorf("toolsFor lists %s for %s, and there's no such tool.", name, key)
				}
			}
		}
	}
	for key := range toolsFor {
		if !seen[key] {
			t.Errorf("toolsFor lists %s, which isn't a staff route any more.", key)
		}
	}
	for key := range withoutTools {
		if !seen[key] {
			t.Errorf("withoutTools lists %s, which isn't a staff route any more.", key)
		}
	}
}

func TestToolsFollowTheNamingRule(t *testing.T) {
	c := tests.New(t)
	registry := core.RegistryFrom(c.Context())

	snake := regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)
	// Core's tools are named for the record they act on rather than for core.
	coreAreas := []string{"clients", "custom_fields", "users", "integrations", "impersonations", "email", "audit"}
	names := map[string]bool{}
	for _, tool := range registry.Tools() {
		if names[tool.Name] {
			t.Errorf("two tools are named %s", tool.Name)
		}
		names[tool.Name] = true

		if !snake.MatchString(tool.Name) || len(tool.Name) > 64 {
			t.Errorf("%s isn't snake_case of 64 characters at most", tool.Name)
		}
		prefixes := []string{tool.Module}
		if tool.Module == "core" {
			prefixes = coreAreas
		}
		if !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(tool.Name, p+"_") }) {
			t.Errorf("%s doesn't start with its module's ID (%s)", tool.Name, strings.Join(prefixes, ", "))
		}
		if tool.Title == "" || tool.Description == "" || tool.Schema == nil || tool.Run == nil {
			t.Errorf("%s needs a title, a description, a schema, and Run", tool.Name)
		}
		if tool.Effect != "read" && tool.Effect != "write" {
			t.Errorf("%s has effect %q; use tools.Read or tools.Write", tool.Name, tool.Effect)
		}
	}
}
