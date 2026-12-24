package branding

import (
	"context"
	"strings"

	"go.laravel.com/head"
	"go.laravel.com/str"
)

// DefaultHead puts the business's name in the head of every page the server sends: the title of a
// page that names none, and the site name in link previews. Link previews and search engines read
// that HTML without running the page's script, so a title set only in React never reaches them.
func DefaultHead(ctx context.Context) error {
	brand, err := Current(ctx)
	if err != nil {
		return err
	}

	head.Merge(ctx, head.Head{
		Title:         brand.Name,
		TitleTemplate: "%s",
		SiteName:      brand.Name,
		Type:          "website",
		TwitterCard:   "summary",
	})

	return nil
}

// descriptionChars is about as much of a description as search results show.
const descriptionChars = 160

// PageHead gives a page its own title, followed by the business's name, and a description.
func PageHead(ctx context.Context, title, description string) error {
	brand, err := Current(ctx)
	if err != nil {
		return err
	}

	head.Merge(ctx, head.Head{
		Title: title,
		// A business named with %s would break the template, which needs it exactly once.
		TitleTemplate: "%s · " + strings.ReplaceAll(brand.Name, "%s", "% s"),
		Description:   str.Limit(description, descriptionChars),
	})

	return nil
}
