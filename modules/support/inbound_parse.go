package support

import (
	"regexp"
	"strings"

	"tradehall/core/inmail"
)

// Email is one inbound message, and NewAttachment a file to add to a reply.
type (
	Email         = inmail.Email
	NewAttachment = inmail.Attachment
)

const maxEmailSize = 10 << 20

// replyMarker is printed at the top of ticket emails. Everything from it down in a reply is the
// quoted email, not the new message.
const replyMarker = "Reply above this line"

var (
	onWrote        = regexp.MustCompile(`(?i)^\s*(on|le|am|el)\s.{1,250}(wrote|écrit|schrieb|escribió)\s*:\s*$`)
	originalHeader = regexp.MustCompile(`(?i)^\s*-{2,}\s*(original message|forwarded message)\s*-{2,}`)
	outlookRule    = regexp.MustCompile(`^\s*_{20,}\s*$`)
	headerLine     = regexp.MustCompile(`(?i)^\s*\*?(from|sent|date|to|subject|cc)\s*:\*?\s`)
	mobileFooter   = regexp.MustCompile(`(?i)^\s*(sent from my |get outlook for )`)
)

// StripQuoted keeps only what the sender wrote, cutting the quoted email a reply carries below
// it and the signature.
func StripQuoted(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")

	cut := len(lines)
	for i, line := range lines {
		joined := line
		if i+1 < len(lines) {
			joined = line + " " + lines[i+1]
		}

		if strings.Contains(strings.ToLower(line), strings.ToLower(replyMarker)) ||
			onWrote.MatchString(line) || (strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "on ") && onWrote.MatchString(joined)) ||
			originalHeader.MatchString(line) || outlookRule.MatchString(line) ||
			line == "-- " || line == "--" ||
			mobileFooter.MatchString(line) ||
			outlookHeaders(lines[i:]) {
			cut = i
			break
		}
	}
	lines = lines[:cut]

	// Whatever is left at the bottom quoted with ">" is the previous message too.
	for len(lines) > 0 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last == "" || strings.HasPrefix(last, ">") {
			lines = lines[:len(lines)-1]
			continue
		}
		break
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// outlookHeaders spots the From/Sent/To/Subject block Outlook puts above a quoted message.
func outlookHeaders(lines []string) bool {
	if len(lines) < 3 || !headerLine.MatchString(lines[0]) || !strings.HasPrefix(strings.ToLower(strings.TrimLeft(lines[0], " *")), "from") {
		return false
	}

	found := 1
	for _, line := range lines[1:min(len(lines), 5)] {
		if headerLine.MatchString(line) {
			found++
		}
	}

	return found >= 3
}
