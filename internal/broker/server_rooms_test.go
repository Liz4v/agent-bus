package broker

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

func newRoomHTTPEnv(t *testing.T) *httpEnv {
	e := newHTTPEnv(t)
	e.s.SetAttachments(t.TempDir(), 1024)
	e.s.SetLogger(slog.New(slog.NewTextHandler(e.logs, nil)))
	return e
}

// sessionFor opens a session for an existing credential.
func (e *httpEnv) sessionFor(cred string) string {
	e.t.Helper()
	code, b := e.do(cred, "POST", "/v1/sessions", struct{}{})
	if code != 201 {
		e.t.Fatalf("create session: %d %s", code, b)
	}
	var r protocol.CreateSessionResponse
	json.Unmarshal(b, &r)
	return r.SessionToken
}

func (e *httpEnv) joinRoom(tok, room string) (int, []byte) {
	return e.do(tok, "POST", "/v1/room/join", protocol.JoinRoomRequest{Room: room})
}

// upload sends a multipart body; fileFirst puts the file part before the post.
func (e *httpEnv) upload(tok string, post any, name, mediaType, content string, fileFirst bool) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	writePost := func() {
		pw, _ := mw.CreateFormField("post")
		b, _ := json.Marshal(post)
		pw.Write(b)
	}
	writeFile := func() {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
		h.Set("Content-Type", mediaType)
		fw, _ := mw.CreatePart(h)
		io.WriteString(fw, content)
	}
	if fileFirst {
		writeFile()
		writePost()
	} else {
		writePost()
		writeFile()
	}
	mw.Close()
	req, _ := http.NewRequest("POST", e.ts.URL+"/v1/room/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func TestRoomRoutesStatusAndErrorCodes(t *testing.T) {
	e := newRoomHTTPEnv(t)
	a, b := e.session(), e.session()
	post := protocol.PostRequest{Kind: "info", Text: "hello"}

	// 401 without a token or with an unknown one, on every route.
	routes := [][2]string{
		{"POST", "/v1/room/join"}, {"POST", "/v1/room/update"}, {"GET", "/v1/room"}, {"DELETE", "/v1/room"},
		{"POST", "/v1/room/posts"}, {"POST", "/v1/room/attachments"}, {"GET", "/v1/room/attachments/1"},
	}
	for _, rt := range routes {
		for _, tok := range []string{"", "bogus"} {
			if code, body := e.do(tok, rt[0], rt[1], struct{}{}); code != 401 || errCode(body) != protocol.CodeUnauthorized {
				t.Errorf("%s %s with %q: %d %s", rt[0], rt[1], tok, code, body)
			}
		}
	}
	// Not in a room.
	for _, rt := range [][3]any{
		{"POST", "/v1/room/update", protocol.UpdateRoomRequest{}}, {"GET", "/v1/room", nil}, {"POST", "/v1/room/posts", post},
	} {
		if code, body := e.do(a, rt[0].(string), rt[1].(string), rt[2]); code != 409 || errCode(body) != protocol.CodeNotInRoom {
			t.Errorf("%s %s: %d %s", rt[0], rt[1], code, body)
		}
	}
	if code, body := e.do(a, "DELETE", "/v1/room", nil); code != 200 || !strings.Contains(string(body), `"left":""`) {
		t.Errorf("leave without a room: %d %s", code, body)
	}
	// Join.
	if code, body := e.joinRoom(a, "bad name"); code != 400 || errCode(body) != protocol.CodeBadName {
		t.Errorf("bad name: %d %s", code, body)
	}
	if code, body := e.do(a, "POST", "/v1/room/join", protocol.JoinRoomRequest{Room: "r", Wake: "loud"}); code != 400 || errCode(body) != protocol.CodeBadRequest {
		t.Errorf("bad wake: %d %s", code, body)
	}
	if code, body := e.do(a, "POST", "/v1/room/join", protocol.JoinRoomRequest{Room: "r", Context: protocol.Context{Note: strings.Repeat("x", 2000)}}); code != 413 || errCode(body) != protocol.CodeTooLarge {
		t.Errorf("long note: %d %s", code, body)
	}
	if code, body := e.do(a, "POST", "/v1/room/join", "{not json"); code != 400 || errCode(body) != protocol.CodeBadRequest {
		t.Errorf("malformed: %d %s", code, body)
	}
	code, body := e.joinRoom(a, "r")
	var view protocol.RoomView
	json.Unmarshal(body, &view)
	if code != 200 || !view.Created || view.Room != "r" {
		t.Fatalf("join: %d %s", code, body)
	}
	if code, body := e.joinRoom(a, "other"); code != 409 || errCode(body) != protocol.CodeInRoom {
		t.Errorf("join another room: %d %s", code, body)
	}
	if code, body := e.joinRoom(b, "R"); code != 200 || strings.Contains(string(body), `"created"`) {
		t.Errorf("second join: %d %s", code, body)
	}
	// Update.
	if code, body := e.do(a, "POST", "/v1/room/update", map[string]any{"wake": "all"}); code != 200 {
		t.Errorf("update: %d %s", code, body)
	}
	if code, body := e.do(a, "POST", "/v1/room/update", map[string]any{"wake": "loud"}); code != 400 || errCode(body) != protocol.CodeBadRequest {
		t.Errorf("update bad wake: %d %s", code, body)
	}
	// Get, with and without history.
	if code, body := e.do(a, "POST", "/v1/room/posts", post); code != 202 || !strings.Contains(string(body), `"id"`) {
		t.Errorf("post: %d %s", code, body)
	}
	for q, wantPosts := range map[string]int{"": 0, "?history=1": 1} {
		code, body := e.do(a, "GET", "/v1/room"+q, nil)
		var v protocol.RoomView
		json.Unmarshal(body, &v)
		if code != 200 || len(v.Posts) != wantPosts || len(v.Members) != 2 {
			t.Errorf("get %q: %d %s", q, code, body)
		}
	}
	// Post errors.
	for _, c := range []struct {
		req  protocol.PostRequest
		code int
		err  string
	}{
		{protocol.PostRequest{Kind: "info", Text: "x", To: []string{"ghost"}}, 400, protocol.CodeNotMember},
		{protocol.PostRequest{Kind: "info", Text: "x", To: []string{"http1"}}, 400, ""},
		{protocol.PostRequest{Kind: "info"}, 400, protocol.CodeEmpty},
		{protocol.PostRequest{Kind: "nope", Text: "x"}, 400, protocol.CodeBadRequest},
		{protocol.PostRequest{Kind: "info", Text: strings.Repeat("x", protocol.MaxMessageBytes+1)}, 413, protocol.CodeTooLarge},
	} {
		code, body := e.do(a, "POST", "/v1/room/posts", c.req)
		if code != c.code || (c.err != "" && errCode(body) != c.err) {
			t.Errorf("post %+v: %d %s", c.req, code, body)
		}
	}
	// A JSON body over 1 MiB is too_large.
	if code, body := e.do(a, "POST", "/v1/room/posts", protocol.PostRequest{Kind: "info", Text: strings.Repeat("y", 2<<20)}); code != 413 || errCode(body) != protocol.CodeTooLarge {
		t.Errorf("over 1 MiB: %d %s", code, body)
	}
	// Leave.
	if code, body := e.do(b, "DELETE", "/v1/room", nil); code != 200 || !strings.Contains(string(body), `"left":"r"`) {
		t.Errorf("leave: %d %s", code, body)
	}
}

func TestRoomAttachUploadAndDownload(t *testing.T) {
	e := newRoomHTTPEnv(t)
	a, b := e.session(), e.session()
	e.joinRoom(a, "r")
	e.joinRoom(b, "r")
	post := protocol.PostRequest{Kind: "info", Text: "see file"}

	// File before post is a bad request.
	if code, body := e.upload(a, post, "f.txt", "text/plain", "data", true); code != 400 || errCode(body) != protocol.CodeBadRequest {
		t.Errorf("file first: %d %s", code, body)
	}
	// Seat is checked before the file is read.
	out := e.session()
	if code, body := e.upload(out, post, "f.txt", "text/plain", "data", false); code != 409 || errCode(body) != protocol.CodeNotInRoom {
		t.Errorf("no seat: %d %s", code, body)
	}
	// The post checks run before the file is read (PR #2 review, finding
	// 4): an over-limit file with a bad post gets the post's error, not 413.
	big := strings.Repeat("x", 1025)
	if code, body := e.upload(a, protocol.PostRequest{Kind: "info"}, "f.txt", "text/plain", big, false); code != 400 || errCode(body) != protocol.CodeEmpty {
		t.Errorf("empty text: %d %s", code, body)
	}
	if code, body := e.upload(a, protocol.PostRequest{Kind: "info", Text: "x", To: []string{"nobody"}}, "f.txt", "text/plain", big, false); code != 400 || errCode(body) != protocol.CodeNotMember {
		t.Errorf("non-member to: %d %s", code, body)
	}
	// Over the limit.
	if code, body := e.upload(a, post, "f.txt", "text/plain", big, false); code != 413 || errCode(body) != protocol.CodeTooLarge {
		t.Errorf("too large: %d %s", code, body)
	}
	// A bad name.
	if code, body := e.upload(a, post, "", "text/plain", "x", false); code != 400 {
		t.Errorf("empty name: %d %s", code, body)
	}
	// A path in the name is reduced to its base.
	code, body := e.upload(a, post, "../../etc/notes.txt", "text/plain", "hello file", false)
	var pr protocol.PostResponse
	json.Unmarshal(body, &pr)
	if code != 202 || pr.ID == 0 || pr.AttachmentID == 0 {
		t.Fatalf("upload: %d %s", code, body)
	}
	_, view := e.do(b, "GET", "/v1/room", nil)
	var v protocol.RoomView
	json.Unmarshal(view, &v)
	if len(v.Attachments) != 1 || v.Attachments[0].Name != "notes.txt" || v.Attachments[0].MediaType != "text/plain" {
		t.Fatalf("manifest: %s", view)
	}
	// Download as a member.
	req, _ := http.NewRequest("GET", e.ts.URL+"/v1/room/attachments/"+i64(pr.AttachmentID), nil)
	req.Header.Set("Authorization", "Bearer "+b)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(got) != "hello file" {
		t.Fatalf("download: %d %q", resp.StatusCode, got)
	}
	if resp.Header.Get("Content-Type") != "application/octet-stream" || resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		resp.Header.Get("Content-Length") != "10" || resp.Header.Get("X-Agent-Bus-Sha256") != v.Attachments[0].SHA256 {
		t.Fatalf("headers: %v", resp.Header)
	}
	if n, _ := url.PathUnescape(resp.Header.Get("X-Agent-Bus-Name")); n != "notes.txt" {
		t.Fatalf("name header: %q", resp.Header.Get("X-Agent-Bus-Name"))
	}
	// A non-member, an unknown id and a non-numeric id are all 404.
	for _, c := range []struct{ tok, id string }{{out, i64(pr.AttachmentID)}, {a, "99999"}, {a, "abc"}, {a, "0"}, {a, "-3"}} {
		if code, body := e.do(c.tok, "GET", "/v1/room/attachments/"+c.id, nil); code != 404 || errCode(body) != protocol.CodeNoSuchAttachment {
			t.Errorf("download %s: %d %s", c.id, code, body)
		}
	}
}

func i64(n int64) string { return strconv.FormatInt(n, 10) }

func TestRoomUploadWithoutStorageIs503(t *testing.T) {
	e := newHTTPEnv(t)
	a := e.session()
	e.joinRoom(a, "r")
	if code, body := e.upload(a, protocol.PostRequest{Kind: "info", Text: "x"}, "f", "text/plain", "x", false); code != 503 || errCode(body) != protocol.CodeUnavailable {
		t.Fatalf("%d %s", code, body)
	}
}

func TestReplacedSessionGets401SessionReplaced(t *testing.T) {
	e := newRoomHTTPEnv(t)
	cred := e.credential()
	s1, s2 := e.sessionFor(cred), e.sessionFor(cred)
	if code, body := e.joinRoom(s1, "r"); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := e.joinRoom(s2, "r"); code != 200 || !strings.Contains(string(body), `"replaced":true`) {
		t.Fatalf("takeover: %d %s", code, body)
	}
	if code, _, body := e.sync(s1, protocol.SyncRequest{}); code != 401 || errCode(body) != protocol.CodeSessionReplaced {
		t.Errorf("sync: %d %s", code, body)
	}
	if code, body := e.send(s1, "x", "y"); code != 401 || errCode(body) != protocol.CodeSessionReplaced {
		t.Errorf("send: %d %s", code, body)
	}
	if code, body := e.do(s1, "GET", "/v1/room", nil); code != 401 || errCode(body) != protocol.CodeSessionReplaced {
		t.Errorf("room: %d %s", code, body)
	}
	if code, _, body := e.sync(s2, protocol.SyncRequest{}); code != 200 {
		t.Errorf("the new session works: %d %s", code, body)
	}
	if code, _, body := e.sync("never-issued", protocol.SyncRequest{}); code != 401 || errCode(body) != protocol.CodeUnauthorized {
		t.Errorf("unknown token: %d %s", code, body)
	}
}

func TestLongPollOpenOnReplacedSessionGetsSessionReplaced(t *testing.T) {
	e := newRoomHTTPEnv(t)
	cred := e.credential()
	s1, s2 := e.sessionFor(cred), e.sessionFor(cred)
	e.joinRoom(s1, "r")
	_, base, _ := e.sync(s1, protocol.SyncRequest{})
	w := make(chan struct {
		code int
		body []byte
	}, 1)
	go func() {
		code, _, body := e.sync(s1, protocol.SyncRequest{Version: base.Version, Wait: 20})
		w <- struct {
			code int
			body []byte
		}{code, body}
	}()
	notYet2(t, w)
	if code, body := e.joinRoom(s2, "r"); code != 200 {
		t.Fatalf("takeover: %d %s", code, body)
	}
	got := <-w
	if got.code != 401 || errCode(got.body) != protocol.CodeSessionReplaced {
		t.Fatalf("open long-poll: %d %s, want 401 session_replaced", got.code, got.body)
	}
}

func notYet2[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("returned too early")
	default:
	}
	// give the request time to reach the broker
	waitALittle()
}

func TestOldChannelRoutesStillGive410(t *testing.T) {
	e := newRoomHTTPEnv(t)
	tok := e.session()
	for _, rt := range [][2]string{{"POST", "/v1/channels"}, {"POST", "/v1/channels/join"}, {"POST", "/v1/leave"}} {
		if code, body := e.do(tok, rt[0], rt[1], struct{}{}); code != 410 || errCode(body) != protocol.CodeUpgradeRequired {
			t.Errorf("%s %s: %d %s", rt[0], rt[1], code, body)
		}
	}
}

func TestRoomLogsHoldNoContentOrSecrets(t *testing.T) {
	e := newRoomHTTPEnv(t)
	a, b := e.session(), e.session()
	e.do(a, "POST", "/v1/room/join", protocol.JoinRoomRequest{Room: "r",
		Context: protocol.Context{Remote: "ctx-remote-marker", Branch: "ctx-branch-marker", Note: "ctx-note-marker"}})
	e.do(b, "POST", "/v1/room/join", protocol.JoinRoomRequest{Room: "r"})
	e.do(a, "POST", "/v1/room/posts", protocol.PostRequest{Kind: "info", Text: "post-text-marker", Pointer: &protocol.Pointer{Repo: "pointer-marker"}})
	e.do(a, "POST", "/v1/room/update", protocol.UpdateRoomRequest{Context: &protocol.Context{Note: "update-note-marker"}})
	e.upload(a, protocol.PostRequest{Kind: "info", Text: "upload-text-marker"}, "name.txt", "text/plain", "file-bytes-marker", false)
	logs := e.logs.String()
	for _, secretStr := range []string{a, b, "ctx-remote-marker", "ctx-branch-marker", "ctx-note-marker", "post-text-marker",
		"pointer-marker", "update-note-marker", "upload-text-marker", "file-bytes-marker"} {
		if strings.Contains(logs, secretStr) {
			t.Fatalf("log contains %q", secretStr)
		}
	}
	for _, want := range []string{"room created", "room joined", "attachment stored"} {
		if !strings.Contains(logs, want) {
			t.Errorf("log lacks %q:\n%s", want, logs)
		}
	}
}

func waitALittle() { time.Sleep(200 * time.Millisecond) }
