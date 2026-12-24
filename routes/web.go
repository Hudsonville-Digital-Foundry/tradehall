package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"tradehall/handlers/accesscheck"
	"tradehall/handlers/auditlog"
	"tradehall/handlers/autoupdates"
	"tradehall/handlers/backups"
	"tradehall/handlers/backupschedules"
	"tradehall/handlers/branding"
	"tradehall/handlers/brandingcode"
	"tradehall/handlers/brandingdarklogos"
	"tradehall/handlers/brandingfavicons"
	"tradehall/handlers/brandinglogos"
	"tradehall/handlers/brandingthemes"
	"tradehall/handlers/clientarchives"
	"tradehall/handlers/clientcontactinvitations"
	"tradehall/handlers/clientcontacts"
	"tradehall/handlers/clientexports"
	"tradehall/handlers/clients"
	"tradehall/handlers/clientstaff"
	"tradehall/handlers/customfieldorders"
	"tradehall/handlers/customfields"
	"tradehall/handlers/customfieldvalues"
	"tradehall/handlers/dashboard"
	"tradehall/handlers/email"
	"tradehall/handlers/emailtests"
	"tradehall/handlers/emailtracking"
	"tradehall/handlers/forgotpasswords"
	"tradehall/handlers/impersonations"
	"tradehall/handlers/integrations"
	"tradehall/handlers/integrationtests"
	"tradehall/handlers/invitations"
	"tradehall/handlers/liveupdates"
	"tradehall/handlers/passwords"
	"tradehall/handlers/pins"
	"tradehall/handlers/portal"
	"tradehall/handlers/portalaccess"
	"tradehall/handlers/profile"
	"tradehall/handlers/recoverycodes"
	"tradehall/handlers/resetpasswords"
	"tradehall/handlers/roles"
	"tradehall/handlers/roletwofactors"
	"tradehall/handlers/search"
	"tradehall/handlers/sentemails"
	"tradehall/handlers/sessions"
	"tradehall/handlers/settings"
	"tradehall/handlers/setup"
	"tradehall/handlers/shortcuts"
	"tradehall/handlers/sidebar"
	"tradehall/handlers/ssosignins"
	"tradehall/handlers/storage"
	"tradehall/handlers/storagecopies"
	"tradehall/handlers/storagetests"
	"tradehall/handlers/themeimports"
	"tradehall/handlers/tour"
	"tradehall/handlers/twofactor"
	"tradehall/handlers/twofactorchallenges"
	"tradehall/handlers/twofactorcodes"
	"tradehall/handlers/twofactorconfirmations"
	"tradehall/handlers/twofactortexts"
	"tradehall/handlers/updatechecks"
	"tradehall/handlers/updateprogress"
	"tradehall/handlers/updateruns"
	"tradehall/handlers/updates"
	"tradehall/handlers/userdeactivations"
	"tradehall/handlers/userimpersonations"
	"tradehall/handlers/userinvitations"
	"tradehall/handlers/users"
	"tradehall/handlers/userssolinks"
	"tradehall/handlers/usertwofactors"
	"tradehall/handlers/webmanifest"
)

// private keeps pages out of search results that only make sense to one person, such as a link
// with a token in it.
var private = head.Head{Robots: "noindex, nofollow"}

func Web(route *routing.Router, cfg *config.Config) {
	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
		route.Get("/login/sso", ssosignins.Create)
		route.Get("/login/sso/callback", ssosignins.Show)
		route.Get("/setup", setup.Create).Name("setup").WithHead(private)
		route.Post("/setup", setup.Store)
		route.Get("/forgot-password", forgotpasswords.Create).Name("password.request")
		route.Post("/forgot-password", forgotpasswords.Store)
		route.Get("/reset-password/{token}", resetpasswords.Create).Name("password.reset").WithHead(private).Middleware(middleware.ThrottlePerMinute(30).WithBucket("password-reset-link"))
		route.Post("/reset-password", resetpasswords.Store)
		route.Get("/two-factor-challenge", twofactorchallenges.Create).WithHead(private)
		route.Post("/two-factor-challenge", twofactorchallenges.Store)
		route.Post("/two-factor-challenge/code", twofactorcodes.Store)
	})

	route.Get("/invitations/{token}", invitations.Show).WithHead(private)
	route.Post("/invitations", invitations.Store)
	route.Get("/branding/logo", brandinglogos.Show)
	route.Get("/branding/logo-dark", brandingdarklogos.Show)
	route.Get("/branding/favicon", brandingfavicons.Show)
	route.Get("/manifest.webmanifest", webmanifest.Show)

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", dashboard.Show).Name("home")
		route.Put("/dashboard/layout", dashboard.UpdateLayout)
		route.Put("/sidebar/layout", sidebar.Update)
		route.Post("/logout", sessions.Destroy)
		route.Put("/impersonation", impersonations.Update)
		route.Delete("/impersonation", impersonations.Destroy)
		route.Get("/portal", portal.Show)
		route.Get("/search", search.Index)
		route.Get("/live", liveupdates.Show)
		route.Post("/pins", pins.Store)
		route.Delete("/pins/{pin}", pins.Destroy)
		route.Get("/tour", tour.Show)
		route.Put("/tour", tour.Update)

		route.Get("/clients", clients.Index)
		route.Get("/clients/create", clients.Create)
		route.Get("/clients/export", clientexports.Show)
		route.Post("/clients", clients.Store)
		route.Get("/clients/{client}", clients.Show).Name("clients.show")
		route.Get("/clients/{client}/edit", clients.Edit)
		route.Put("/clients/{client}", clients.Update)
		route.Put("/clients/{client}/staff", clientstaff.Update)
		route.Post("/clients/{client}/archive", clientarchives.Store)
		route.Delete("/clients/{client}/archive", clientarchives.Destroy)
		route.Post("/clients/{client}/contacts", clientcontacts.Store)
		route.Put("/clients/{client}/contacts/{contact}", clientcontacts.Update)
		route.Delete("/clients/{client}/contacts/{contact}", clientcontacts.Destroy)
		route.Post("/clients/{client}/contacts/{contact}/invitation", clientcontactinvitations.Store)

		route.Put("/custom-fields/{entity}/{record}", customfieldvalues.Update)

		route.Get("/settings", settings.Index)
		route.Get("/settings/profile", profile.Edit)
		route.Put("/settings/profile", profile.Update)
		route.Get("/settings/password", passwords.Edit)
		route.Put("/settings/password", passwords.Update)
		route.Get("/settings/two-factor", twofactor.Show)
		route.Post("/settings/two-factor", twofactor.Store)
		route.Delete("/settings/two-factor", twofactor.Destroy)
		route.Post("/settings/two-factor/confirmation", twofactorconfirmations.Store)
		route.Post("/settings/two-factor/text", twofactortexts.Store)
		route.Post("/settings/two-factor/recovery-codes", recoverycodes.Store)

		route.Get("/settings/shortcuts", shortcuts.Edit)
		route.Put("/settings/shortcuts", shortcuts.Update)
		route.Delete("/settings/shortcuts", shortcuts.Destroy)

		route.Get("/settings/users", users.Index)
		route.Get("/settings/users/create", users.Create)
		route.Post("/settings/users", users.Store)
		route.Get("/settings/users/{user}/edit", users.Edit)
		route.Put("/settings/users/{user}", users.Update)
		route.Post("/settings/users/{user}/deactivation", userdeactivations.Store)
		route.Delete("/settings/users/{user}/deactivation", userdeactivations.Destroy)
		route.Post("/settings/users/{user}/invitation", userinvitations.Store)
		route.Delete("/settings/users/{user}/two-factor", usertwofactors.Destroy)
		route.Delete("/settings/users/{user}/sso", userssolinks.Destroy)
		route.Post("/settings/users/{user}/impersonation", userimpersonations.Store)
		route.Get("/settings/impersonations", impersonations.Index)

		route.Get("/settings/roles", roles.Index)
		route.Get("/settings/roles/create", roles.Create)
		route.Post("/settings/roles", roles.Store)
		route.Get("/settings/roles/{role}/edit", roles.Edit)
		route.Put("/settings/roles/{role}", roles.Update)
		route.Delete("/settings/roles/{role}", roles.Destroy)
		route.Put("/settings/roles/{role}/two-factor", roletwofactors.Update)
		route.Get("/settings/check-access", accesscheck.Index)
		route.Get("/settings/audit-log", auditlog.Index)
		route.Put("/settings/audit-log", auditlog.Update)
		route.Get("/settings/portal-access", portalaccess.Index)
		route.Put("/settings/portal-access", portalaccess.Update)

		route.Get("/settings/branding", branding.Edit)
		route.Put("/settings/branding", branding.Update)
		route.Post("/settings/branding/logo", brandinglogos.Store)
		route.Delete("/settings/branding/logo", brandinglogos.Destroy)
		route.Post("/settings/branding/logo-dark", brandingdarklogos.Store)
		route.Delete("/settings/branding/logo-dark", brandingdarklogos.Destroy)
		route.Post("/settings/branding/favicon", brandingfavicons.Store)
		route.Delete("/settings/branding/favicon", brandingfavicons.Destroy)
		route.Get("/settings/branding/theme", brandingthemes.Edit)
		route.Put("/settings/branding/theme", brandingthemes.Update)
		route.Delete("/settings/branding/theme", brandingthemes.Destroy)
		route.Post("/settings/branding/theme/import", themeimports.Store)
		route.Get("/settings/branding/code", brandingcode.Edit)
		route.Put("/settings/branding/code", brandingcode.Update)

		route.Get("/settings/custom-fields", customfields.Index)
		route.Post("/settings/custom-fields", customfields.Store)
		route.Put("/settings/custom-fields/order", customfieldorders.Update)
		route.Put("/settings/custom-fields/{field}", customfields.Update)
		route.Delete("/settings/custom-fields/{field}", customfields.Destroy)

		route.Get("/settings/integrations", integrations.Index)
		route.Put("/settings/integrations/{integration}", integrations.Update)
		route.Delete("/settings/integrations/{integration}", integrations.Destroy)
		route.Post("/settings/integrations/{integration}/test", integrationtests.Store)

		route.Get("/settings/email", email.Edit)
		route.Put("/settings/email", email.Update)
		route.Put("/settings/email/tracking", emailtracking.Update)
		route.Post("/settings/email/test", emailtests.Store)
		route.Get("/settings/sent-email", sentemails.Index)
		route.Get("/settings/sent-email/{email}", sentemails.Show)
		route.Get("/settings/sent-email/{email}/html", sentemails.Body)

		route.Get("/settings/storage", storage.Edit)
		route.Put("/settings/storage", storage.Update)
		route.Post("/settings/storage/test", storagetests.Store)
		route.Post("/settings/storage/copy", storagecopies.Store)
		route.Get("/settings/backups", backups.Index)
		route.Post("/settings/backups", backups.Store)
		route.Put("/settings/backups/schedule", backupschedules.Update)
		route.Get("/settings/backups/{location}/{name}", backups.Show)
		route.Delete("/settings/backups/{location}/{name}", backups.Destroy)

		route.Get("/settings/updates", updates.Show).Name("settings.updates")
		route.Post("/settings/updates/check", updatechecks.Store)
		route.Post("/settings/updates/run", updateruns.Store)
		route.Get("/settings/updates/progress", updateprogress.Show)
		route.Put("/settings/updates/auto", autoupdates.Update)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
