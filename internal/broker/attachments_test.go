package broker

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

type attachEnv struct {
	s     *Store
	dir   string
	alice roomUser
	bob   roomUser
}

func newAttachEnv(t *testing.T) *attachEnv {
	t.Helper()
	s, _ := openTestStore(t)
	dir := filepath.Join(t.TempDir(), "attachments")
	s.SetAttachments(dir, 1024)
	e := &attachEnv{s: s, dir: dir, alice: newRoomUser(t, s, "alice"), bob: newRoomUser(t, s, "bob")}
	joinRoom(t, s, e.alice, "r", "")
	joinRoom(t, s, e.bob, "r", "")
	return e
}

// upload runs receiveFile and AttachPost for content as session u.
func (e *attachEnv) upload(t *testing.T, u roomUser, name, media, content string) (int64, int64, error) {
	t.Helper()
	tmp, size, sha, err := receiveFile(strings.NewReader(content), e.dir, e.s.maxAttach)
	if err != nil {
		return 0, 0, err
	}
	return e.s.AttachPost(bg, u.session, protocol.PostRequest{Kind: "info", Text: "file"}, tmp, name, media, size, sha)
}

func (e *attachEnv) files(t *testing.T, sub string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.dir, sub))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, f := range entries {
		out = append(out, f.Name())
	}
	return out
}

func TestAttachmentUploadStoresFile(t *testing.T) {
	e := newAttachEnv(t)
	roomRows(t, e.s, e.alice.session)
	post, att, err := e.upload(t, e.bob, "notes.txt", "text/plain", "hello world")
	if err != nil || post == 0 || att == 0 {
		t.Fatalf("upload: %d %d %v", post, att, err)
	}
	var roomID int64
	e.s.db.QueryRow("SELECT room_id FROM room_attachments WHERE id = ?", att).Scan(&roomID)
	path := filepath.Join(e.dir, strconv.FormatInt(roomID, 10), strconv.FormatInt(att, 10))
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "hello world" {
		t.Fatalf("stored file: %q %v", b, err)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Fatalf("file mode %v", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(filepath.Dir(path)); fi.Mode().Perm() != 0o700 {
			t.Fatalf("room dir mode %v", fi.Mode().Perm())
		}
	}
	sum := sha256.Sum256([]byte("hello world"))
	v, _ := e.s.Room(bg, e.alice.session, true)
	if len(v.Attachments) != 1 || v.Attachments[0].Size != 11 || v.Attachments[0].SHA256 != hex.EncodeToString(sum[:]) ||
		v.Attachments[0].Name != "notes.txt" || v.Attachments[0].MediaType != "text/plain" || v.Attachments[0].Account != "bob" {
		t.Fatalf("manifest: %+v", v.Attachments)
	}
	if len(v.Posts) != 1 || v.Posts[0].Attachment == nil || !v.Posts[0].AttachmentKept {
		t.Fatalf("post: %+v", v.Posts)
	}
	rows := roomRows(t, e.s, e.alice.session)
	var got *protocol.Message
	for i := range rows {
		if rows[i].Kind == protocol.KindRoomPost {
			got = &rows[i]
		}
	}
	if got == nil || got.Room.Attachment == nil || got.Room.Attachment.ID != att {
		t.Fatalf("fan-out row lacks the attachment: %+v", rows)
	}
	// A readable copy comes back through OpenAttachment.
	meta, f, err := e.s.OpenAttachment(bg, e.alice.session, att)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "hello world" || meta.Name != "notes.txt" || meta.Size != 11 {
		t.Fatalf("open: %q %+v", b, meta)
	}
}

func TestAttachmentOverLimitLeavesNoTempFile(t *testing.T) {
	e := newAttachEnv(t)
	_, _, err := e.upload(t, e.bob, "big", "", strings.Repeat("x", 1025))
	wantCode(t, err, errFileTooLarge(0))
	if left := e.files(t, "tmp"); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
	// Exactly at the limit is fine.
	if _, _, err := e.upload(t, e.bob, "ok", "", strings.Repeat("x", 1024)); err != nil {
		t.Fatal(err)
	}
}

func TestAttachmentPruneKeepsTombstone(t *testing.T) {
	e := newAttachEnv(t)
	var ids []int64
	for i := 0; i < protocol.RoomKeepAttachments+1; i++ {
		_, att, err := e.upload(t, e.bob, "f"+strconv.Itoa(i)+".bin", "", "data"+strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, att)
	}
	var roomID int64
	e.s.db.QueryRow("SELECT room_id FROM room_attachments LIMIT 1").Scan(&roomID)
	rd := strconv.FormatInt(roomID, 10)
	if got := e.files(t, rd); len(got) != protocol.RoomKeepAttachments {
		t.Fatalf("files after prune: %v", got)
	}
	if _, err := os.Stat(filepath.Join(e.dir, rd, strconv.FormatInt(ids[0], 10))); !os.IsNotExist(err) {
		t.Fatalf("the first file must be deleted: %v", err)
	}
	var kept int
	if err := e.s.db.QueryRow("SELECT kept FROM room_attachments WHERE id = ?", ids[0]).Scan(&kept); err != nil || kept != 0 {
		t.Fatalf("tombstone row: kept=%d %v", kept, err)
	}
	v, _ := e.s.Room(bg, e.alice.session, true)
	if len(v.Attachments) != protocol.RoomKeepAttachments {
		t.Fatalf("manifest has %d", len(v.Attachments))
	}
	for _, a := range v.Attachments {
		if a.ID == ids[0] {
			t.Fatal("the pruned attachment is still in the manifest")
		}
	}
	first := v.Posts[0]
	if first.Attachment == nil || first.Attachment.Name != "f0.bin" || first.AttachmentKept {
		t.Fatalf("pruned post: %+v", first)
	}
	// Download: the pruned one is gone, in the caller's room.
	_, _, err := e.s.OpenAttachment(bg, e.alice.session, ids[0])
	wantCode(t, err, ErrAttachmentGone)
	// A kept row whose file vanished is gone too.
	os.Remove(filepath.Join(e.dir, rd, strconv.FormatInt(ids[1], 10)))
	_, _, err = e.s.OpenAttachment(bg, e.alice.session, ids[1])
	wantCode(t, err, ErrAttachmentGone)
}

func TestAttachmentRollbackLeavesNoFile(t *testing.T) {
	e := newAttachEnv(t)
	tmp, size, sha, err := receiveFile(strings.NewReader("data"), e.dir, 1024)
	if err != nil {
		t.Fatal(err)
	}
	// A forced not_member after the file was renamed into place.
	_, _, err = e.s.AttachPost(bg, e.alice.session, protocol.PostRequest{Kind: "info", Text: "x", To: []string{"ghost"}}, tmp, "a", "", size, sha)
	wantCode(t, err, errNotMember(""))
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("temp file survived: %v", err)
	}
	var roomID int64
	e.s.db.QueryRow("SELECT id FROM rooms").Scan(&roomID)
	if got := e.files(t, strconv.FormatInt(roomID, 10)); len(got) != 0 {
		t.Fatalf("renamed file survived: %v", got)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM room_attachments") != 0 {
		t.Fatal("attachment row survived the rollback")
	}
	// A session with no seat: the temp file goes too.
	out := newRoomUser(t, e.s, "outsider")
	tmp, size, sha, _ = receiveFile(strings.NewReader("data"), e.dir, 1024)
	_, _, err = e.s.AttachPost(bg, out.session, protocol.PostRequest{Kind: "info", Text: "x"}, tmp, "a", "", size, sha)
	wantCode(t, err, ErrNotInRoom)
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("temp file survived: %v", err)
	}
}

func TestAttachmentOpenAccessRules(t *testing.T) {
	e := newAttachEnv(t)
	_, att, err := e.upload(t, e.bob, "a", "", "x")
	if err != nil {
		t.Fatal(err)
	}
	out := newRoomUser(t, e.s, "outsider")
	_, _, err = e.s.OpenAttachment(bg, out.session, att)
	wantCode(t, err, ErrNoSuchAttachment)
	// A member of another room sees the same answer as for an unknown id.
	other := newRoomUser(t, e.s, "other")
	joinRoom(t, e.s, other, "elsewhere", "")
	_, _, err = e.s.OpenAttachment(bg, other.session, att)
	wantCode(t, err, ErrNoSuchAttachment)
	_, _, err = e.s.OpenAttachment(bg, e.alice.session, 99999)
	wantCode(t, err, ErrNoSuchAttachment)
}

func TestAttachmentNameValidationAndMediaType(t *testing.T) {
	e := newAttachEnv(t)
	for _, name := range []string{"", "a\x00b", "a\nb", strings.Repeat("x", protocol.MaxAttachmentName+1), "bad\xff"} {
		_, _, err := e.upload(t, e.bob, name, "", "x")
		wantCode(t, err, badRequest(""))
	}
	if left := e.files(t, "tmp"); len(left) != 0 {
		t.Fatalf("temp files left after refused names: %v", left)
	}
	if _, _, err := e.upload(t, e.bob, strings.Repeat("é", 127), "", "x"); err != nil {
		t.Fatalf("254 bytes of UTF-8 must pass: %v", err)
	}
	cases := map[string]string{
		"text/plain":                "text/plain",
		"application/x-tar":         "application/x-tar",
		"image/svg+xml":             "image/svg+xml",
		"":                          "application/octet-stream",
		"text/plain; charset=utf-8": "application/octet-stream",
		"noslash":                   "application/octet-stream",
		"a/b/c":                     "application/octet-stream",
		"text/pl ain":               "application/octet-stream",
		"text/plain\n":              "application/octet-stream",
		strings.Repeat("a", 100) + "/" + strings.Repeat("b", 100): "application/octet-stream",
	}
	for in, want := range cases {
		if got := sanitizeMediaType(in); got != want {
			t.Errorf("sanitizeMediaType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAttachmentWithoutStorageIsUnavailable(t *testing.T) {
	s, _ := openTestStore(t)
	a := newRoomUser(t, s, "alice")
	joinRoom(t, s, a, "r", "")
	dir := t.TempDir()
	tmp := filepath.Join(dir, "up")
	os.WriteFile(tmp, []byte("x"), 0o600)
	_, _, err := s.AttachPost(bg, a.session, protocol.PostRequest{Kind: "info", Text: "x"}, tmp, "a", "", 1, "")
	wantCode(t, err, ErrUploadsDisabled)
	if e, ok := err.(*Error); !ok || e.Status != 503 || e.Code != protocol.CodeUnavailable {
		t.Fatalf("want 503 unavailable, got %v", err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatal("the temp file must be removed")
	}
}

func TestAttachmentRoomCloseRemovesDirectory(t *testing.T) {
	e := newAttachEnv(t)
	if _, _, err := e.upload(t, e.bob, "a", "", "x"); err != nil {
		t.Fatal(err)
	}
	var roomID int64
	e.s.db.QueryRow("SELECT id FROM rooms").Scan(&roomID)
	rd := filepath.Join(e.dir, strconv.FormatInt(roomID, 10))
	if _, err := os.Stat(rd); err != nil {
		t.Fatal(err)
	}
	e.s.LeaveRoom(bg, e.alice.session)
	if _, err := os.Stat(rd); err != nil {
		t.Fatal("the room is still open")
	}
	e.s.LeaveRoom(bg, e.bob.session)
	if _, err := os.Stat(rd); !os.IsNotExist(err) {
		t.Fatalf("the directory of a closed room must go: %v", err)
	}
}

func TestCleanAttachments(t *testing.T) {
	e := newAttachEnv(t)
	var kept []int64
	for i := 0; i < protocol.RoomKeepAttachments+1; i++ {
		_, att, err := e.upload(t, e.bob, "f", "", "d")
		if err != nil {
			t.Fatal(err)
		}
		kept = append(kept, att)
	}
	var roomID int64
	e.s.db.QueryRow("SELECT id FROM rooms").Scan(&roomID)
	rd := filepath.Join(e.dir, strconv.FormatInt(roomID, 10))
	// A stray file (a pruned attachment whose delete did not run), temp files,
	// and the directory of a room that no longer exists.
	stray := filepath.Join(rd, strconv.FormatInt(kept[0], 10))
	os.WriteFile(stray, []byte("old"), 0o600)
	os.WriteFile(filepath.Join(rd, "junk"), []byte("j"), 0o600)
	os.MkdirAll(filepath.Join(e.dir, "tmp"), 0o700)
	os.WriteFile(filepath.Join(e.dir, "tmp", "up-1"), []byte("t"), 0o600)
	os.MkdirAll(filepath.Join(e.dir, "4242"), 0o700)
	os.WriteFile(filepath.Join(e.dir, "4242", "7"), []byte("z"), 0o600)
	if err := e.s.CleanAttachments(bg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("the stray file must go")
	}
	if _, err := os.Stat(filepath.Join(rd, "junk")); !os.IsNotExist(err) {
		t.Fatal("a file that is no kept id must go")
	}
	if got := e.files(t, "tmp"); len(got) != 0 {
		t.Fatalf("tmp: %v", got)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "4242")); !os.IsNotExist(err) {
		t.Fatal("the directory of a vanished room must go")
	}
	if got := e.files(t, strconv.FormatInt(roomID, 10)); len(got) != protocol.RoomKeepAttachments {
		t.Fatalf("kept files must stay: %v", got)
	}
}
