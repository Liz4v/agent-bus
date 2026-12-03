package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWakes(t *testing.T) {
	cases := []struct {
		name string
		m    Message
		want bool
	}{
		{"post wake", Message{Kind: KindRoomPost, Room: &RoomMeta{Wake: true}}, true},
		{"post no wake", Message{Kind: KindRoomPost, Room: &RoomMeta{}}, false},
		{"post nil room", Message{Kind: KindRoomPost}, false},
		{"joined", Message{Kind: KindRoomJoined, Room: &RoomMeta{Wake: true}}, false},
		{"left", Message{Kind: KindRoomLeft, Room: &RoomMeta{Wake: true}}, false},
		{"member", Message{Kind: KindRoomMember, Room: &RoomMeta{Wake: true}}, false},
		{"text", Message{Kind: KindText}, true},
		{"peer_left", Message{Kind: KindPeerLeft}, true},
		{"peer_removed", Message{Kind: KindPeerRemoved}, true},
		{"registration_pending", Message{Kind: KindRegistrationPending}, true},
		{"peer_disconnected", Message{Kind: KindPeerDisconnected}, false},
		{"peer_reconnected", Message{Kind: KindPeerReconnected}, false},
	}
	for _, c := range cases {
		if got := Wakes(c.m); got != c.want {
			t.Errorf("%s: Wakes = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestValidSender(t *testing.T) {
	for _, s := range []string{"bob", "agent-bus", "alice@standup", "a.b@c_d"} {
		if !ValidSender(s) {
			t.Errorf("ValidSender(%q) = false", s)
		}
	}
	for _, s := range []string{"a@b@c", "@x", "x@", "a b", "", "a@", "a@b c", strings.Repeat("a", 65)} {
		if ValidSender(s) {
			t.Errorf("ValidSender(%q) = true", s)
		}
	}
}

func TestValidWakeAndKind(t *testing.T) {
	for _, s := range []string{"quiet", "normal", "all"} {
		if !ValidWake(s) {
			t.Errorf("ValidWake(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Quiet", "loud"} {
		if ValidWake(s) {
			t.Errorf("ValidWake(%q) = true", s)
		}
	}
	for _, s := range []string{"request", "answer", "info"} {
		if !ValidPostKind(s) {
			t.Errorf("ValidPostKind(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Request", "text"} {
		if ValidPostKind(s) {
			t.Errorf("ValidPostKind(%q) = true", s)
		}
	}
}

func TestRoomJSONShapes(t *testing.T) {
	meta := RoomMeta{
		Room: "standup", PostID: 3, PostKind: PostKindRequest, To: []string{"bob"},
		Moderator: true, Topic: true, Pointer: &Pointer{Repo: "r"},
		Attachment: &Attachment{ID: 1, Name: "a.txt", MediaType: "text/plain", Size: 2, SHA256: "ab"},
		Wake:       true, Member: &Member{Account: "bob", Wake: WakeQuiet}, Event: EventJoined,
	}
	b, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"room", "post_id", "post_kind", "to", "moderator", "topic", "pointer", "attachment", "wake", "member", "event"} {
		if _, ok := m[k]; !ok {
			t.Errorf("RoomMeta JSON lacks %q: %s", k, b)
		}
	}
	var back RoomMeta
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Room != "standup" || back.Attachment == nil || back.Attachment.SHA256 != "ab" || back.Member.Account != "bob" || !back.Wake {
		t.Errorf("round trip lost data: %+v", back)
	}

	view := RoomView{
		Room: "standup", Created: true,
		Members:     []Member{{Account: "alice", You: true, Wake: WakeNormal, Connected: true, JoinedAt: 5}},
		Topic:       &Topic{Text: "t", Account: "alice", At: 6},
		Attachments: []Attachment{{ID: 1, Name: "a"}},
		Posts:       []RoomPost{{ID: 1, Account: "alice", Kind: PostKindInfo, Text: "hi", At: 7, AttachmentKept: true, Attachment: &Attachment{ID: 1}}},
	}
	b, err = json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	m = nil
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"room", "created", "members", "topic", "attachments", "posts"} {
		if _, ok := m[k]; !ok {
			t.Errorf("RoomView JSON lacks %q: %s", k, b)
		}
	}
	if _, ok := m["replaced"]; ok {
		t.Errorf("replaced should be omitted when false: %s", b)
	}
	var vb RoomView
	if err := json.Unmarshal(b, &vb); err != nil || vb.Posts[0].Attachment == nil || !vb.Posts[0].AttachmentKept || vb.Topic.Text != "t" {
		t.Errorf("view round trip: %v %+v", err, vb)
	}

	plain, _ := json.Marshal(Message{ID: 1, Kind: KindText, Text: "x"})
	if strings.Contains(string(plain), `"room"`) {
		t.Errorf("plain message carries room: %s", plain)
	}
}
