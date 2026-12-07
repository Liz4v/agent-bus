package shim

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// isRoomKind reports whether kind is one of the room row kinds.
func isRoomKind(kind string) bool {
	switch kind {
	case protocol.KindRoomPost, protocol.KindRoomJoined, protocol.KindRoomLeft, protocol.KindRoomMember:
		return true
	}
	return false
}

// attrs builds a run of ` name="value"` attributes, skipping empty values.
// Every value is escaped; names are fixed by the caller.
type attrs struct{ sb strings.Builder }

func (a *attrs) add(name, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(&a.sb, ` %s="%s"`, name, escapeAttr(value))
}

func (a *attrs) flag(name string, on bool) {
	if on {
		fmt.Fprintf(&a.sb, ` %s="true"`, name)
	}
}

func (a *attrs) String() string { return a.sb.String() }

func rfc3339(at int64) string { return time.Unix(at, 0).UTC().Format(time.RFC3339) }

// safeName returns s when it is a valid name and fallback otherwise. It keeps
// peer-controlled text out of the sentences the shim writes itself.
func safeName(s, fallback string) string {
	if protocol.ValidName(s) {
		return s
	}
	return fallback
}

// postFields is what a room-post element shows, from a row or from a view.
type postFields struct {
	room, account, kind string
	to                  []string
	moderator, topic    bool
	pointer             *protocol.Pointer
	attachment          *protocol.Attachment
	attachmentKept      *bool // set in views only
	text                string
	at                  int64
}

func roomPostElem(f postFields) string {
	var a attrs
	a.add("room", f.room)
	a.add("from-account", f.account)
	a.add("kind", f.kind)
	a.add("to", strings.Join(f.to, ","))
	a.flag("moderator", f.moderator)
	a.flag("topic", f.topic)
	if f.pointer != nil {
		a.add("repo", f.pointer.Repo)
		a.add("commit", f.pointer.Commit)
		a.add("path", f.pointer.Path)
	}
	if f.attachment != nil {
		a.add("attachment", strconv.FormatInt(f.attachment.ID, 10))
		a.add("attachment-name", f.attachment.Name)
		a.add("attachment-size", strconv.FormatInt(f.attachment.Size, 10))
		if f.attachmentKept != nil && !*f.attachmentKept {
			a.add("attachment-kept", "false")
		}
	}
	a.add("at", rfc3339(f.at))
	return "<room-post" + a.String() + ">" + escapeContent(f.text) + "</room-post>"
}

// contextAttrs lists a member's self-reported context as escaped attributes.
func contextAttrs(a *attrs, c protocol.Context) {
	a.add("remote", c.Remote)
	a.add("branch", c.Branch)
	a.add("commit", c.Commit)
	a.add("directory", c.Directory)
}

// eventSentence is the fixed sentence for a membership event. It is written
// here, never taken from the broker's text; only validated names and wake
// levels are put into it.
func eventSentence(event, account, wake string) string {
	who := safeName(account, "a member")
	lvl := ""
	if protocol.ValidWake(wake) {
		lvl = wake
	}
	switch event {
	case protocol.EventJoined:
		return who + " joined the room."
	case protocol.EventRejoined:
		return who + " rejoined from a new session."
	case protocol.LeaveLeft:
		return who + " left the room."
	case protocol.LeaveEnded:
		return who + "'s session ended."
	case protocol.LeaveLost:
		return who + " lost its connection and its seat was released."
	case protocol.LeaveRemoved:
		return who + "'s account was removed by the hostmaster."
	case protocol.EventWake:
		if lvl != "" {
			return who + " changed their wake level to " + lvl + "."
		}
		return who + " changed their wake level."
	case protocol.EventContext:
		return who + " updated their context."
	case protocol.EventWakeContext:
		if lvl != "" {
			return who + " changed their wake level to " + lvl + " and updated their context."
		}
		return who + " changed their wake level and updated their context."
	}
	return who + "'s membership in the room changed."
}

// neutralEvent is the sentence for a room row that carries no room metadata
// (delivered by an older broker after a rollback).
const neutralEvent = "A room message or event arrived without details (the broker was rolled back to an older version), so it cannot be shown."

// frameRoomRow frames one room row as untrusted data (R14).
func frameRoomRow(m protocol.Message) string {
	account := ""
	if m.FromAccount != nil {
		account = *m.FromAccount
	}
	if m.Room == nil {
		var a attrs
		a.add("from-account", account)
		a.add("kind", m.Kind)
		a.add("at", rfc3339(m.At))
		return "<room-event" + a.String() + ">" + neutralEvent + "</room-event>"
	}
	r := m.Room
	if m.Kind == protocol.KindRoomPost {
		return roomPostElem(postFields{room: r.Room, account: account, kind: r.PostKind, to: r.To, moderator: r.Moderator,
			topic: r.Topic, pointer: r.Pointer, attachment: r.Attachment, text: m.Text, at: m.At})
	}
	var a attrs
	a.add("room", r.Room)
	a.add("account", account)
	a.add("kind", m.Kind)
	wake := ""
	note := ""
	if r.Member != nil {
		contextAttrs(&a, r.Member.Context)
		wake = r.Member.Wake
		a.add("wake", wake)
		note = r.Member.Context.Note
	}
	a.add("at", rfc3339(m.At))
	content := eventSentence(r.Event, account, wake)
	if note != "" {
		content += "\nNote: " + escapeContent(note)
	}
	return "<room-event" + a.String() + ">" + content + "</room-event>"
}

// RenderRoomView renders a room view for join and room_info: the preamble, a
// header built from validated names only, the members, the topic, the kept
// attachments and the posts, all peer-controlled text inside escaped elements.
// The posts are capped at limit bytes, newest kept, with a count of the older
// ones left out.
func RenderRoomView(v protocol.RoomView, limit int) string {
	var sb strings.Builder
	sb.WriteString(Preamble)
	how := ""
	switch {
	case v.Created:
		how = " (you created it)"
	case v.Replaced:
		how = " (you took over your account's seat from an older session)"
	}
	fmt.Fprintf(&sb, "\n\nYou are in room %s%s. %d member(s).", safeName(v.Room, "(unnamed)"), how, len(v.Members))
	if v.TookName != "" {
		came := ""
		if v.TookUnread > 0 {
			came = fmt.Sprintf(" (%d unread message(s) and event(s)): call read", v.TookUnread)
		}
		fmt.Fprintf(&sb, " The name %s came with the seat%s.", safeName(v.TookName, "(unnamed)"), came)
	}
	for _, m := range v.Members {
		var a attrs
		a.add("account", m.Account)
		a.flag("you", m.You)
		a.add("wake", m.Wake)
		a.add("connected", strconv.FormatBool(m.Connected))
		contextAttrs(&a, m.Context)
		a.add("joined-at", rfc3339(m.JoinedAt))
		sb.WriteString("\n\n<room-member" + a.String() + ">" + escapeContent(m.Context.Note) + "</room-member>")
	}
	if v.Topic != nil {
		var a attrs
		a.add("account", v.Topic.Account)
		a.add("at", rfc3339(v.Topic.At))
		sb.WriteString("\n\n<room-topic" + a.String() + ">" + escapeContent(v.Topic.Text) + "</room-topic>")
	}
	for _, at := range v.Attachments {
		var a attrs
		a.add("id", strconv.FormatInt(at.ID, 10))
		a.add("name", at.Name)
		a.add("media-type", at.MediaType)
		a.add("size", strconv.FormatInt(at.Size, 10))
		a.add("sha256", at.SHA256)
		a.add("account", at.Account)
		a.add("at", rfc3339(at.At))
		sb.WriteString("\n\n<room-attachment" + a.String() + "></room-attachment>")
	}
	// Posts: keep the newest that fit.
	framed := make([]string, len(v.Posts))
	for i, p := range v.Posts {
		kept := p.AttachmentKept
		framed[i] = roomPostElem(postFields{room: safeName(v.Room, ""), account: p.Account, kind: p.Kind, to: p.To, moderator: p.Moderator,
			topic: p.Topic, pointer: p.Pointer, attachment: p.Attachment, attachmentKept: &kept, text: p.Text, at: p.At})
	}
	first, used := len(framed), 0
	for i := len(framed) - 1; i >= 0; i-- {
		if first < len(framed) && used+len(framed[i]) > limit {
			break
		}
		used += len(framed[i])
		first = i
	}
	if first > 0 {
		fmt.Fprintf(&sb, "\n\n%d older post(s) not shown.", first)
	}
	for _, f := range framed[first:] {
		sb.WriteString("\n\n" + f)
	}
	return sb.String()
}
