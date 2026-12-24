package bootstrap

import (
	"html/template"
	"strings"

	"go.laravel.com/view"
	"go.laravel.com/web"

	"tradehall/core/branding"
	"tradehall/core/models"
)

// rootBranding is what app.html needs on a full page load: the theme, fonts, favicon, and the
// owner's custom code.
type rootBranding struct {
	Name       string
	FaviconURL string
	FontURL    string
	ThemeColor string
	ThemeCSS   template.CSS
	Appearance string
	CustomCSS  template.CSS
	CustomHead template.HTML
	CustomBody template.HTML
}

// shareRootBranding gives app.html the theme and custom code. An Inertia visit doesn't render the
// root view again, so it skips the work.
func shareRootBranding(r *web.Request, next web.Next) *web.Response {
	if r.Header.Get("X-Inertia") != "" {
		return next(r)
	}

	brand, err := branding.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	theme, err := branding.CurrentTheme(r)
	if err != nil {
		return web.Fail(err)
	}

	root := rootBranding{
		Name:       brand.Name,
		FontURL:    theme.FontURL(),
		ThemeColor: theme.Light["sidebar"],
		ThemeCSS:   theme.CSS(),
		Appearance: theme.Appearance,
	}
	if brand.FaviconURL != nil {
		root.FaviconURL = *brand.FaviconURL
	}

	if customCodeRuns(r) {
		code, err := branding.CurrentCode(r)
		if err != nil {
			return web.Fail(err)
		}
		if code.OnStaffPages || !isStaffPage(r) {
			// Owner-written and trusted: only holders of branding.code can save it...
			root.CustomCSS = template.CSS(code.CSS)
			root.CustomHead = template.HTML(code.Head)
			root.CustomBody = template.HTML(code.BodyEnd)
		}
	}

	return next(view.Share(r, "branding", root))
}

// brandHead names the business in the head of every page the server sends, for link previews and
// search results, which never run the page's script.
func brandHead(r *web.Request, next web.Next) *web.Response {
	if err := branding.DefaultHead(r); err != nil {
		return web.Fail(err)
	}

	return next(r)
}

// customCodeRuns is false in safe mode and on the page that edits the code, so a broken script
// can always be fixed.
func customCodeRuns(r *web.Request) bool {
	return !branding.SafeMode() && !strings.HasPrefix(r.URL.Path, "/settings/branding/code")
}

func isStaffPage(r *web.Request) bool {
	user := models.CurrentUser(r)

	return user != nil && user.IsStaff() && !strings.HasPrefix(r.URL.Path, "/portal")
}

// customHTML is the markup-only slots of the owner's custom code, for pages clients and guests see.
func customHTML(r *web.Request) (map[string]string, error) {
	if !customCodeRuns(r) || isStaffPage(r) {
		return nil, nil
	}

	code, err := branding.CurrentCode(r)
	if err != nil {
		return nil, err
	}

	return map[string]string{
		"portal_header": code.PortalHeader,
		"portal_footer": code.PortalFooter,
		"login_footer":  code.LoginFooter,
	}, nil
}
