package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

type seen struct {
	method, path, query, auth, ctype string
	body                             []byte
}

// fakeRoomServer records every request and answers with handler.
func fakeRoomServer(t *testing.T, handler http.HandlerFunc) (*Client, func() []seen) {
	t.Helper()
	var mu sync.Mutex
	var got []seen
	srv, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), b})
		mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(b))
		handler(w, r)
	}))
	c, err := New(Config{BaseURL: srv.URL, Pin: pin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c, func() []seen { mu.Lock(); defer mu.Unlock(); return append([]seen(nil), got...) }
}

func jsonReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func TestRoomCallsMethodPathAndBody(t *testing.T) {
	c, reqs := fakeRoomServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/room/posts":
			jsonReply(w, 202, protocol.PostResponse{ID: 7})
		case r.Method == "DELETE":
			jsonReply(w, 200, protocol.LeaveRoomResponse{Left: "r"})
		default:
			jsonReply(w, 200, protocol.RoomView{Room: "r", Created: true})
		}
	})
	v, err := c.JoinRoom(bg, "tok", protocol.JoinRoomRequest{Room: "r", Wake: "quiet", Context: protocol.Context{Branch: "b"}})
	if err != nil || v.Room != "r" || !v.Created {
		t.Fatalf("join: %+v %v", v, err)
	}
	wake := "all"
	if _, err := c.UpdateRoom(bg, "tok", protocol.UpdateRoomRequest{Wake: &wake}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Room(bg, "tok", false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Room(bg, "tok", true); err != nil {
		t.Fatal(err)
	}
	pr, err := c.Post(bg, "tok", protocol.PostRequest{Kind: "info", Text: "hi", To: []string{"bob"}})
	if err != nil || pr.ID != 7 {
		t.Fatalf("post: %+v %v", pr, err)
	}
	lv, err := c.LeaveRoom(bg, "tok")
	if err != nil || lv.Left != "r" {
		t.Fatalf("leave: %+v %v", lv, err)
	}
	got := reqs()
	want := []struct{ method, path, query string }{
		{"POST", "/v1/room/join", ""}, {"POST", "/v1/room/update", ""}, {"GET", "/v1/room", ""},
		{"GET", "/v1/room", "history=1"}, {"POST", "/v1/room/posts", ""}, {"DELETE", "/v1/room", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("%d requests", len(got))
	}
	for i, w := range want {
		if got[i].method != w.method || got[i].path != w.path || got[i].query != w.query || got[i].auth != "Bearer tok" {
			t.Errorf("request %d: %+v, want %+v", i, got[i], w)
		}
	}
	var jr protocol.JoinRoomRequest
	json.Unmarshal(got[0].body, &jr)
	if jr.Room != "r" || jr.Wake != "quiet" || jr.Context.Branch != "b" || got[0].ctype != "application/json" {
		t.Errorf("join body: %s", got[0].body)
	}
	var ur map[string]any
	json.Unmarshal(got[1].body, &ur)
	if ur["wake"] != "all" || ur["context"] != nil {
		t.Errorf("update body: %s", got[1].body)
	}
	if len(got[2].body) != 0 || got[2].ctype != "" {
		t.Errorf("a GET carries no body: %+v", got[2])
	}
}

func TestPostWithAttachmentStreamsPostThenFile(t *testing.T) {
	var parts []string
	var fileName, fileType, content, postJSON string
	c, _ := fakeRoomServer(t, func(w http.ResponseWriter, r *http.Request) {
		mr, err := r.MultipartReader()
		if err != nil {
			jsonReply(w, 400, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: "bad_request", Message: err.Error()}})
			return
		}
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			parts = append(parts, p.FormName())
			if p.FormName() == "post" {
				postJSON = string(b)
			} else {
				// The raw parameter: p.FileName() applies filepath.Base,
				// which on Windows cuts at the backslash in the name.
				_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
				fileName, fileType, content = params["filename"], p.Header.Get("Content-Type"), string(b)
			}
		}
		jsonReply(w, 202, protocol.PostResponse{ID: 1, AttachmentID: 2})
	})
	big := strings.Repeat("0123456789", 200_000) // 2 MB, streamed
	pr, err := c.PostWithAttachment(bg, "tok", protocol.PostRequest{Kind: "info", Text: "see"}, `we"ird\na…é.txt`, "text/plain", strings.NewReader(big))
	if err != nil || pr.ID != 1 || pr.AttachmentID != 2 {
		t.Fatalf("%+v %v", pr, err)
	}
	if strings.Join(parts, ",") != "post,file" {
		t.Fatalf("part order: %v", parts)
	}
	if fileName != `we"ird\na…é.txt` || fileType != "text/plain" || content != big {
		t.Fatalf("file part: name=%q type=%q len=%d", fileName, fileType, len(content))
	}
	var req protocol.PostRequest
	if json.Unmarshal([]byte(postJSON), &req) != nil || req.Text != "see" {
		t.Fatalf("post part: %s", postJSON)
	}
}

func TestPostWithAttachmentReaderErrorFails(t *testing.T) {
	c, _ := fakeRoomServer(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		jsonReply(w, 202, protocol.PostResponse{ID: 1})
	})
	_, err := c.PostWithAttachment(bg, "tok", protocol.PostRequest{Kind: "info", Text: "x"}, "f", "", errReader{})
	if err == nil {
		t.Fatal("a failing file reader must fail the upload")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestFetchAttachmentWritesBytesAndReturnsHeaderMetadata(t *testing.T) {
	c, reqs := fakeRoomServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", "5")
		w.Header().Set("X-Agent-Bus-Name", url.PathEscape("na me é.bin"))
		w.Header().Set("X-Agent-Bus-Sha256", "abc123")
		w.Write([]byte("hello"))
	})
	var buf bytes.Buffer
	att, err := c.FetchAttachment(bg, "tok", 42, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if buf.String() != "hello" || att.ID != 42 || att.Name != "na me é.bin" || att.Size != 5 || att.SHA256 != "abc123" {
		t.Fatalf("%q %+v", buf.String(), att)
	}
	if r := reqs()[0]; r.method != "GET" || r.path != "/v1/room/attachments/42" || r.auth != "Bearer tok" {
		t.Fatalf("%+v", r)
	}
}

func TestRoomErrorMapping(t *testing.T) {
	c, _ := fakeRoomServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/room/attachments/1":
			jsonReply(w, 410, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeAttachmentGone, Message: "gone"}})
		case r.URL.Path == "/v1/room/attachments/2":
			http.NotFound(w, r)
		case r.URL.Path == "/v1/room/attachments":
			jsonReply(w, 409, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeNotInRoom, Message: "not in a room"}})
		case r.URL.Path == "/v1/room/posts":
			jsonReply(w, 401, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeSessionReplaced, Message: "replaced"}})
		default:
			jsonReply(w, 409, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeNotInRoom, Message: "not in a room"}})
		}
	})
	_, err := c.Room(bg, "t", false)
	wantAPI(t, err, 409, protocol.CodeNotInRoom)
	_, err = c.FetchAttachment(bg, "t", 1, io.Discard)
	wantAPI(t, err, 410, protocol.CodeAttachmentGone)
	_, err = c.FetchAttachment(bg, "t", 2, io.Discard)
	var mf *MissingFeatureError
	if !errors.As(err, &mf) || mf.Status != 404 || mf.Feature != protocol.FeatureRooms {
		t.Fatalf("got %v, want a rooms MissingFeatureError", err)
	}
	_, err = c.PostWithAttachment(bg, "t", protocol.PostRequest{Kind: "info", Text: "x"}, "f", "", strings.NewReader("x"))
	wantAPI(t, err, 409, protocol.CodeNotInRoom)
	_, err = c.Post(bg, "t", protocol.PostRequest{Kind: "info", Text: "x"})
	wantAPI(t, err, 401, protocol.CodeSessionReplaced)
	var ae *APIError
	if !asAPI(err, &ae) || !ae.Is(ErrUnauthorized) {
		t.Fatal("session_replaced is a 401 and must still match ErrUnauthorized")
	}
}

func asAPI(err error, target **APIError) bool { return errors.As(err, target) }
