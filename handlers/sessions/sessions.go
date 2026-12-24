package sessions

import (
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"tradehall/core/branding"
	"tradehall/core/impersonation"
	"tradehall/core/models"
	"tradehall/core/sso"
	"tradehall/core/twofactor"
	"tradehall/handlers/setup"
)

type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

func Create(r *web.Request) *web.Response {
	needed, err := setup.Needed(r)
	if err != nil {
		return web.Fail(err)
	}
	if needed {
		return web.RedirectRoute("setup")
	}

	brand, err := branding.Current(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := branding.PageHead(r, "Log in", "Log in to "+brand.Name+"."); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("Auth/Login", inertia.Props{"sso": ssoButton(r)})
}

// SSOButton is the login page's "Sign in with …" button.
type SSOButton struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// ssoButton is the button for the connected single sign-on provider, or nil when none is.
func ssoButton(r *web.Request) *SSOButton {
	cfg := sso.Current(r)
	if !cfg.Ready() {
		return nil
	}

	return &SSOButton{Label: cfg.ButtonLabel(), Href: "/login/sso"}
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(5)
	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()

	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("email", "Too many login attempts. Please try again later."))
		}

		return web.Fail(err)
	}

	user, err := auth.Validate[models.User](r, form.Email, form.Password)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil || !user.IsActive() {
		if err := rate.Hit(r, key, limit); err != nil {
			return web.Fail(err)
		}

		return web.Invalid("email", "These credentials do not match our records.")
	}

	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}
	if user.HasTwoFactor() {
		twofactor.StartChallenge(r, user, form.Remember)

		return web.Redirect("/two-factor-challenge")
	}
	if err := auth.Login(r, user, form.Remember); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntendedRoute("home")
}

func Destroy(r *web.Request) *web.Response {
	// Signing out while viewing as a contact ends the view: a logout would also sign the contact
	// out of every device.
	if current, ok := impersonation.Current(r); ok {
		if err := impersonation.End(r, current, impersonation.SignedOut); err != nil {
			return web.Fail(err)
		}
		inertia.ClearHistory(r)

		return web.Redirect(impersonation.BackTo(current))
	}

	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}

	inertia.ClearHistory(r)

	return web.RedirectRoute("login")
}
