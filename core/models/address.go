package models

import (
	"context"
	"regexp"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Address is a client's billing address, with the same parts Stripe takes.
type Address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// Address is the client's own billing address, which is empty when none is saved.
func (c Client) Address() Address {
	text := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}

	return Address{
		Line1: text(c.AddressLine1), Line2: text(c.AddressLine2), City: text(c.City),
		State: text(c.State), PostalCode: text(c.PostalCode), Country: text(c.Country),
	}
}

// Clean trims each part and upper-cases the country and a two-letter state.
func (a Address) Clean() Address {
	a.Line1, a.Line2, a.City = strings.TrimSpace(a.Line1), strings.TrimSpace(a.Line2), strings.TrimSpace(a.City)
	a.State, a.PostalCode = strings.TrimSpace(a.State), strings.TrimSpace(a.PostalCode)
	a.Country = strings.ToUpper(strings.TrimSpace(a.Country))
	if len(a.State) == 2 {
		a.State = strings.ToUpper(a.State)
	}

	return a
}

func (a Address) IsZero() bool {
	return a == Address{}
}

// Problem says which part of a cleaned address is missing or wrong, as a field name and a
// message, or "" when it's complete or empty. Stripe Tax needs the street, city, postal code,
// and country, and a state in the US and Canada.
func (a Address) Problem() (string, string) {
	switch {
	case a.IsZero():
		return "", ""
	case a.Line1 == "":
		return "line1", "Add the street address."
	case a.City == "":
		return "city", "Add the city."
	case a.PostalCode == "":
		return "postal_code", "Add the ZIP or postal code."
	case !countryCode.MatchString(a.Country):
		return "country", "Use a two-letter country code, such as US."
	case a.State == "" && (a.Country == "US" || a.Country == "CA"):
		return "state", "Add the state or province."
	}

	return "", ""
}

// Values are the client columns that hold the address, with empty parts as NULL.
func (a Address) Values() db.Values {
	return db.Values{
		"address_line1": orNil(a.Line1), "address_line2": orNil(a.Line2), "city": orNil(a.City),
		"state": orNil(a.State), "postal_code": orNil(a.PostalCode), "country": orNil(a.Country),
	}
}

// Lines are the address as it's printed: street lines, then "City, ST 49426", then the country
// unless it's the US.
func (a Address) Lines() []string {
	lines := []string{}
	for _, line := range []string{a.Line1, a.Line2} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	place := strings.TrimSpace(strings.Join([]string{a.State, a.PostalCode}, " "))
	if a.City != "" && place != "" {
		place = a.City + ", " + place
	} else if a.City != "" {
		place = a.City
	}
	if place != "" {
		lines = append(lines, place)
	}
	if a.Country != "" && a.Country != "US" {
		lines = append(lines, a.Country)
	}

	return lines
}

// BillingAddress is the address a client is billed at: its own, else its parent's, else empty.
func BillingAddress(ctx context.Context, clientID int64) (Address, error) {
	client, err := model.Find[Client](ctx, clientID)
	if err != nil {
		return Address{}, err
	}
	if address := client.Address(); !address.IsZero() || client.ParentID == nil {
		return address, nil
	}
	parent, err := model.Find[Client](ctx, *client.ParentID)
	if err != nil {
		return Address{}, err
	}

	return parent.Address(), nil
}

// SetAddress puts the address on a client that's yet to be saved.
func (c *Client) SetAddress(a Address) {
	c.AddressLine1, c.AddressLine2, c.City = orNil(a.Line1), orNil(a.Line2), orNil(a.City)
	c.State, c.PostalCode, c.Country = orNil(a.State), orNil(a.PostalCode), orNil(a.Country)
}

func orNil(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
