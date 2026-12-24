package application

import (
	"fmt"
	"strings"
)

// withoutReadOnlyListings takes out of a command line each command substitution
// that only lists files, so that the rest can be judged as PartNeedsSlot judges
// a line (mw-gq6.2002). A listing is one $( ) whose whole content is one grep or
// one git ls-files, with nothing inside that expands, redirects, chains or
// escapes, and a | only between quotes: it reads the worktree and prints file
// names, and it is replaced by a plain word. It says whether a $( is left: an
// unclosed one, a nested one and any other command in one stay.
func withoutReadOnlyListings(command string) (rest string, substitutes bool) {
	var out strings.Builder
	for {
		at := strings.Index(command, "$(")
		if at < 0 {
			out.WriteString(command)
			break
		}
		content, size, ok := readOnlyListing(command[at+2:])
		if !ok || !listsFiles(content) {
			out.WriteString(command[:at+2])
			command = command[at+2:]
			continue
		}
		out.WriteString(command[:at])
		out.WriteString("listing")
		command = command[at+2+size:]
	}
	rest = out.String()
	return rest, strings.Contains(rest, "$(")
}

// readOnlyListing reads from just after a "$(" to its closing ")": the content,
// the bytes taken including the ")", and whether nothing in it expands,
// redirects, chains or escapes.
func readOnlyListing(text string) (content string, size int, ok bool) {
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\n' || c == '\r' || c == '\\' || c == '`' || c == '$' || c == '(' || c == '{' || c == '}':
			return "", 0, false
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == ')' {
				return "", 0, false
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ')':
			return text[:i], i + 1, true
		case strings.IndexByte(";&|<>", c) >= 0:
			return "", 0, false
		}
	}
	return "", 0, false
}

// listsFiles says a substitution's content is one grep or one git ls-files.
func listsFiles(content string) bool {
	fields := strings.Fields(content)
	switch {
	case len(fields) == 0:
		return false
	case fields[0] == "grep":
		return true
	case fields[0] == "git" && len(fields) > 1 && fields[1] == "ls-files":
		return true
	}
	return false
}

// PartSlotReason says why a part takes the rig's merge slot, in words that name
// the piece of its command that decided it, and is empty exactly when PartNeedsSlot
// is false (mw-gq6.2003): the first forbidden character outside a read-only
// listing, or the first step that begins with none of slotFreeRunners. A Builder
// told only that the slot is held by a landing reads it as the landing's wait; one
// told that its command holds a $( knows the cause is its own.
func PartSlotReason(part GatePart) string {
	line := part.Command
	if part.SlotLine != "" {
		line = part.SlotLine
	}
	command, _ := withoutReadOnlyListings(strings.TrimSpace(line))
	if command == "" {
		return "it has no command to judge"
	}
	if at := strings.IndexAny(command, ";|<>`$(){}\n"); at >= 0 {
		return "its command holds " + forbiddenPiece(command, at)
	}
	for _, step := range strings.Split(command, "&&") {
		fields := strings.Fields(step)
		// A leading VAR=value belongs to the command that follows.
		for len(fields) > 0 && strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "-") {
			fields = fields[1:]
		}
		if joined := strings.Join(fields, " "); !slotFreeStep(joined) {
			if joined == "" {
				return "its command has an empty step beside a &&"
			}
			return fmt.Sprintf("its step `%s` is not one known to leave the merge target alone", clippedTo(joined, 80))
		}
	}
	return ""
}

// forbiddenPiece names the character at command[at], which PartNeedsSlot will
// not let a slot-free command hold: a substitution is named whole, as far as its
// closing parenthesis.
func forbiddenPiece(command string, at int) string {
	switch c := command[at]; {
	case c == '\n':
		return "a newline"
	case c == '$' && strings.HasPrefix(command[at:], "$("):
		piece := command[at:]
		if end := strings.IndexByte(piece, ')'); end >= 0 {
			piece = piece[:end+1]
		}
		return "`" + clippedTo(piece, 80) + "`"
	default:
		return "`" + string(c) + "`"
	}
}
