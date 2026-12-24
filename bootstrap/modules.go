package bootstrap

import (
	laravel "go.laravel.com"

	"tradehall/backups"
	"tradehall/core"
	"tradehall/modules/agents"
	"tradehall/modules/agreements"
	"tradehall/modules/assessments"
	"tradehall/modules/assets"
	"tradehall/modules/automations"
	"tradehall/modules/backoffice"
	"tradehall/modules/booking"
	"tradehall/modules/bugsink"
	"tradehall/modules/chat"
	"tradehall/modules/cloudflare"
	"tradehall/modules/contracts"
	"tradehall/modules/domains"
	"tradehall/modules/forms"
	"tradehall/modules/invoicing"
	"tradehall/modules/leads"
	"tradehall/modules/m365"
	"tradehall/modules/mcp"
	"tradehall/modules/monitoring"
	"tradehall/modules/notifications"
	"tradehall/modules/onepassword"
	"tradehall/modules/projects"
	"tradehall/modules/proposals"
	"tradehall/modules/reports"
	"tradehall/modules/security"
	"tradehall/modules/shopify"
	"tradehall/modules/stripe"
	"tradehall/modules/support"
	"tradehall/modules/timesheets"
	"tradehall/modules/umami"
	"tradehall/modules/websites"
	"tradehall/modules/workspace"
)

// modules are the modules this build of Tradehall ships with. To add one, import its package
// and list it here. Each brings its own routes, migrations, permissions, and pages.
func modules() []laravel.Package {
	return core.Install(
		backups.New(),
		agents.New(),
		agreements.New(),
		assessments.New(),
		automations.New(),
		backoffice.New(),
		booking.New(),
		bugsink.New(),
		chat.New(),
		cloudflare.New(),
		contracts.New(),
		forms.New(),
		domains.New(),
		invoicing.New(),
		leads.New(),
		m365.New(),
		workspace.New(),
		onepassword.New(),
		assets.New(),
		reports.New(),
		security.New(),
		mcp.New(),
		monitoring.New(),
		notifications.New(),
		projects.New(),
		proposals.New(),
		shopify.New(),
		stripe.New(),
		support.New(),
		timesheets.New(),
		umami.New(),
		websites.New(),
	)
}
