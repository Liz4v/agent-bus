package protocol

import (
	"strings"
	"time"
)

// Meeting room limits (Architect R18).
const (
	// RoomKeepPosts is the size of a room's post window.
	RoomKeepPosts = 20
	// RoomKeepAttachments is how many attachments a room keeps.
	RoomKeepAttachments = 5
	// DefaultMaxAttachmentBytes is the default per-file upload limit.
	DefaultMaxAttachmentBytes = 50 << 20

	MaxContextField   = 256
	MaxContextNote    = 1024
	MaxPointerField   = 512
	MaxMediaType      = 128
	MaxAttachmentName = 255

	// ReplacedKeep is how long the broker remembers that a session token
	// belonged to a session a takeover of its room seat or its name ended (R19).
	ReplacedKeep = 24 * time.Hour
)

// Leave reasons carried in RoomMeta.Event of a room_left row.
const (
	LeaveLeft    = "left"
	LeaveEnded   = "ended"
	LeaveLost    = "lost"
	LeaveRemoved = "removed"
)

// Other RoomMeta.Event values.
const (
	EventJoined      = "joined"
	EventRejoined    = "rejoined"
	EventWake        = "wake"
	EventContext     = "context"
	EventWakeContext = "wake_context"
)

// Wake levels (R5).
const (
	WakeQuiet  = "quiet"
	WakeNormal = "normal"
	WakeAll    = "all"
)

// Post kinds (R4). They are named PostKind* because PostRequest is the wire
// type of a post.
const (
	PostKindRequest = "request"
	PostKindAnswer  = "answer"
	PostKindInfo    = "info"
)

// Room message kinds.
const (
	KindRoomPost   = "room_post"
	KindRoomJoined = "room_joined"
	KindRoomLeft   = "room_left"
	KindRoomMember = "room_member"
)

// Room error codes.
const (
	CodeInRoom           = "in_room"            // 409
	CodeNotInRoom        = "not_in_room"        // 409
	CodeNotMember        = "not_member"         // 400
	CodeNoSuchAttachment = "no_such_attachment" // 404
	CodeAttachmentGone   = "attachment_gone"    // 410
	// CodeSessionReplaced is a 401 on any session route: another session of
	// the same account took this session's room seat or name (R19).
	CodeSessionReplaced = "session_replaced"
)

// ValidWake reports whether s is a wake level.
func ValidWake(s string) bool {
	switch s {
	case WakeQuiet, WakeNormal, WakeAll:
		return true
	}
	return false
}

// ValidPostKind reports whether s is a post kind.
func ValidPostKind(s string) bool {
	switch s {
	case PostKindRequest, PostKindAnswer, PostKindInfo:
		return true
	}
	return false
}

// ValidSender reports whether s may appear as a sender label in the wake
// output: a valid name (the system sender included) or account@room, where
// both halves are valid names.
func ValidSender(s string) bool {
	if ValidName(s) {
		return true
	}
	a, r, ok := strings.Cut(s, "@")
	return ok && ValidName(a) && ValidName(r)
}

// Wakes reports whether an unread row should wake an idle session. A room
// post wakes only when the broker set the per-recipient flag at delivery.
func Wakes(m Message) bool {
	if m.Kind == KindRoomPost {
		return m.Room != nil && m.Room.Wake
	}
	return IsWaking(m.Kind)
}

// Context is a member's self-reported working context.
type Context struct {
	Remote    string `json:"remote,omitempty"`
	Branch    string `json:"branch,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Directory string `json:"directory,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Pointer points at a place in a git repository.
type Pointer struct {
	Repo   string `json:"repo,omitempty"`
	Commit string `json:"commit,omitempty"`
	Path   string `json:"path,omitempty"`
}

// POST /v1/room/join
type JoinRoomRequest struct {
	Room    string  `json:"room"`
	Wake    string  `json:"wake"`
	Context Context `json:"context"`
}

// POST /v1/room/update
type UpdateRoomRequest struct {
	Wake    *string  `json:"wake,omitempty"`
	Context *Context `json:"context,omitempty"`
}

// POST /v1/room/posts (and the post part of an upload)
type PostRequest struct {
	Kind      string   `json:"kind"`
	To        []string `json:"to,omitempty"`
	Moderator bool     `json:"moderator,omitempty"`
	Topic     bool     `json:"topic,omitempty"`
	Pointer   *Pointer `json:"pointer,omitempty"`
	Text      string   `json:"text"`
}

type PostResponse struct {
	ID           int64 `json:"id"`
	AttachmentID int64 `json:"attachment_id,omitempty"`
}

// DELETE /v1/room. Left is the room that was left, or "" if there was none.
type LeaveRoomResponse struct {
	Left string `json:"left"`
}

// Member is one seat of a room, shown by its supervisor's account name.
type Member struct {
	Account   string  `json:"account"`
	You       bool    `json:"you,omitempty"`
	Wake      string  `json:"wake"`
	Context   Context `json:"context"`
	Connected bool    `json:"connected"`
	JoinedAt  int64   `json:"joined_at"`
}

// Topic is a room's current topic.
type Topic struct {
	Text    string `json:"text"`
	Account string `json:"account"`
	At      int64  `json:"at"`
}

// Attachment is the metadata of a room attachment.
type Attachment struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Account   string `json:"account,omitempty"`
	At        int64  `json:"at,omitempty"`
}

// RoomPost is one post of the window.
type RoomPost struct {
	ID        int64    `json:"id"`
	Account   string   `json:"account"`
	Kind      string   `json:"kind"`
	To        []string `json:"to,omitempty"`
	Moderator bool     `json:"moderator,omitempty"`
	Topic     bool     `json:"topic,omitempty"`
	Pointer   *Pointer `json:"pointer,omitempty"`
	// Attachment is set when the post carried a file, kept or not.
	Attachment     *Attachment `json:"attachment,omitempty"`
	AttachmentKept bool        `json:"attachment_kept,omitempty"`
	Text           string      `json:"text"`
	At             int64       `json:"at"`
}

// RoomView answers join, update and GET /v1/room.
type RoomView struct {
	Room     string `json:"room"`
	Created  bool   `json:"created,omitempty"`
	Replaced bool   `json:"replaced,omitempty"`
	// TookName is the name that came with a seat takeover (the new session
	// held none); TookUnread counts the messages and events that moved.
	TookName    string       `json:"took_name,omitempty"`
	TookUnread  int          `json:"took_unread,omitempty"`
	Members     []Member     `json:"members"`
	Topic       *Topic       `json:"topic"`
	Attachments []Attachment `json:"attachments"`
	Posts       []RoomPost   `json:"posts"`
}

// RoomMeta rides on a room inbox row (Message.Room).
type RoomMeta struct {
	Room       string      `json:"room"`
	PostID     int64       `json:"post_id,omitempty"`
	PostKind   string      `json:"post_kind,omitempty"`
	To         []string    `json:"to,omitempty"`
	Moderator  bool        `json:"moderator,omitempty"`
	Topic      bool        `json:"topic,omitempty"`
	Pointer    *Pointer    `json:"pointer,omitempty"`
	Attachment *Attachment `json:"attachment,omitempty"`
	Wake       bool        `json:"wake,omitempty"`
	Member     *Member     `json:"member,omitempty"`
	Event      string      `json:"event,omitempty"`
}
