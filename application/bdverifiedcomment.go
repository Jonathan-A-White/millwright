package application

import (
	"context"
	"encoding/json"
	"strings"
)

// commentText is the text a bd comment / bd comments add call writes: the
// words after the bead id, or the file of -f / --file, or the value of -m /
// --message. id is "" when the call names no bead; ok is false when the text
// cannot be told (no text, or a file that cannot be read).
func (c bdCall) commentText(readFile func(string) ([]byte, error)) (id, text string, ok bool) {
	if c.sub != "comment" && !(c.sub == "comments" && len(c.positional()) > 0 && c.positional()[0] == "add") {
		return "", "", false
	}
	pos := c.positional()
	if c.sub == "comments" {
		pos = pos[1:]
	}
	if len(pos) == 0 {
		return "", "", false
	}
	id = pos[0]
	for i := 0; i < len(c.rest); i++ {
		arg := c.rest[i]
		name, value, joined := strings.Cut(arg, "=")
		if !joined && i+1 < len(c.rest) {
			value = c.rest[i+1]
		}
		switch name {
		case "-m", "--message":
			return id, value, value != ""
		case "-f", "--file":
			if readFile == nil || value == "" {
				return id, "", false
			}
			body, err := readFile(value)
			return id, string(body), err == nil
		}
	}
	if len(pos) < 2 {
		return id, "", false
	}
	return id, strings.Join(pos[1:], " "), true
}

// guardVerifiedComment is the check of a comment before bd writes it: a text
// opening VERIFIED on a bead with a HOW TO CHECK IT and no VERIFIED records the
// landing as verified by his use, so mw bd refuses it as mw note does, and says
// what to open it with instead (mw-gq6.2097, after mw-gq6.2094). A bead that
// cannot be read, or a text that cannot be told, is not stopped. It reports
// whether the comment was refused (said on Err).
func (r BdRetry) guardVerifiedComment(ctx context.Context, args []string) bool {
	call := parseBdCall(args)
	id, text, ok := call.commentText(r.ReadFile)
	if !ok || !beginsWithVerifiedWord(text) {
		return false
	}
	run, err := r.Program.Run(ctx, append(append([]string(nil), call.globals...), "comments", id, "--json"))
	if err != nil || run.Exit != 0 {
		return false
	}
	var listed []struct {
		Author string `json:"author"`
		Text   string `json:"text"`
	}
	if json.Unmarshal([]byte(run.Stdout), &listed) != nil {
		return false
	}
	comments := make([]Comment, 0, len(listed))
	for _, l := range listed {
		comments = append(comments, Comment{Author: l.Author, Text: l.Text})
	}
	why := verifiedNoteRefusal(id, text, comments)
	if why == "" {
		return false
	}
	r.say("mw bd: %s: nothing was written\n", why)
	return true
}
