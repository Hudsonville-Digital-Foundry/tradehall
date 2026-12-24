// Package tests builds a Tradehall application for feature tests, with helpers for the people and
// records most tests start from.
package tests

import (
	"fmt"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"tradehall/bootstrap"
	"tradehall/core/models"
)

var testEnv = map[string]string{
	"APP_NAME":                "Tradehall",
	"APP_ENV":                 "testing",
	"APP_DEBUG":               "true",
	"BCRYPT_ROUNDS":           "4",
	"BROADCAST_CONNECTION":    "discard",
	"CACHE_STORE":             "memory",
	"FEATURE_STORE":           "memory",
	"INERTIA_SSR":             "false",
	"MAIL_MAILER":             "log",
	"OTEL_SDK_DISABLED":       "true",
	"QUEUE_CONNECTION":        "sync",
	"SEARCH_ENGINE":           "database",
	"SESSION_DRIVER":          "memory",
	"SMS_SENDER":              "log",
	"WORKFLOW_STORE":          "memory",
	"ANTHROPIC_API_KEY":       "",
	"STRIPE_SECRET":           "",
	"STRIPE_WEBHOOK_SECRET":   "",
	"SUPPORT_NOTIFY_ADDRESS":  "",
	"SUPPORT_INBOUND_ADDRESS": "",
	"SUPPORT_INBOUND_TOKEN":   "",
	"SUPPORT_IMAP_HOST":       "",
	"SECURITY_INBOUND_TOKEN":  "",
	"TWILIO_ACCOUNT_SID":      "",
	"TRADEHALL_UPDATE_CHECK":  "false",
}

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	return build(t, append([]laraveltest.Option{laraveltest.Env(testEnv), laraveltest.RefreshDatabase}, with...))
}

// OnFile builds the app on an empty SQLite file of its own, outside a test transaction, for code
// that drops and creates tables. Migrate it first with c.Command("migrate --force").
func OnFile(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	file := laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite:" + filepath.Join(t.TempDir(), "test.sqlite")})

	return build(t, append([]laraveltest.Option{laraveltest.Env(testEnv), file}, with...))
}

func build(t testing.TB, with []laraveltest.Option) *laraveltest.Client {
	client := laraveltest.New(t, bootstrap.Options(), with...)
	testOf[client] = t
	t.Cleanup(func() { delete(testOf, client); delete(counter, client) })

	return client
}

// Page checks a response is the Inertia page component. Module pages live under
// modules/<id>/resources/js/pages, which AssertInertia's file check doesn't know about, so this
// compares the component name only.
func Page(res *webtest.Response, component string) *webtest.Response {
	bare := *res
	bare.Request = nil
	bare.AssertInertia(component)

	return res
}

// Owner is a staff member whose role holds every permission.
func Owner(c *laraveltest.Client) *models.User {
	return StaffWith(c, "*")
}

// StaffWith is a staff member whose role holds exactly these permissions.
func StaffWith(c *laraveltest.Client, permissions ...string) *models.User {
	testOf[c].Helper()

	role := models.Role{Name: fmt.Sprintf("Role %d", next(c))}
	must(c, model.Create(c.Context(), &role))
	for _, permission := range permissions {
		must(c, model.Create(c.Context(), &models.RolePermission{RoleID: role.ID, Permission: permission}))
	}

	return user(c, models.User{RoleID: &role.ID})
}

// Client is a client business with nothing else set up: no contacts, so no one to email.
func Client(c *laraveltest.Client) *models.Client {
	testOf[c].Helper()

	client := models.Client{Name: fmt.Sprintf("Client %d", next(c))}
	must(c, model.Create(c.Context(), &client))

	return &client
}

// ClientWithOffice is a client whose only contact is its front office, as its primary and
// billing contact, with no portal login.
func ClientWithOffice(c *laraveltest.Client) *models.Client {
	testOf[c].Helper()

	client := Client(c)
	email := fmt.Sprintf("office%d@client.test", client.ID)
	must(c, model.Create(c.Context(), &models.ClientContact{ClientID: client.ID, Name: "Front office", Email: &email, IsPrimary: true, IsBilling: true}))

	return client
}

// ContactOf is a portal contact who works at the client.
func ContactOf(c *laraveltest.Client, client *models.Client) *models.User {
	return user(c, models.User{ClientID: &client.ID})
}

func user(c *laraveltest.Client, account models.User) *models.User {
	testOf[c].Helper()

	n := next(c)
	password, err := hash.Make(c.Context(), "password")
	must(c, err)
	account.Name = fmt.Sprintf("Person %d", n)
	account.Email = fmt.Sprintf("person%d@tradehall.test", n)
	account.Password = password
	must(c, model.Create(c.Context(), &account))

	return &account
}

var (
	testOf  = map[*laraveltest.Client]testing.TB{}
	counter = map[*laraveltest.Client]int{}
)

func next(c *laraveltest.Client) int {
	counter[c]++
	return counter[c]
}

func must(c *laraveltest.Client, err error) {
	testOf[c].Helper()
	if err != nil {
		testOf[c].Fatal(err)
	}
}

// SkipOnSQLite skips a test that needs the database outside the test's transaction, such as a
// backup, which SQLite's in-memory test database can't give. The backups package tests SQLite
// backups against a database file instead.
func SkipOnSQLite(c *laraveltest.Client, why string) {
	if db.From(c.Context()).Dialect() == db.SQLite {
		testOf[c].Skip("SQLite tests run in memory: " + why)
	}
}
