package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// attachmentTimeout bounds an upload or a download; the 15 s callTimeout is
// far too short for 50 MiB.
const attachmentTimeout = 10 * time.Minute

// JoinRoom seats the session in a room, creating it if needed.
func (c *Client) JoinRoom(ctx context.Context, token string, req protocol.JoinRoomRequest) (protocol.RoomView, error) {
	var out protocol.RoomView
	err := c.do(ctx, protocol.FeatureRooms, token, "POST", "/v1/room/join", req, &out, callTimeout)
	return out, err
}

// UpdateRoom changes the session's wake level or context in place.
func (c *Client) UpdateRoom(ctx context.Context, token string, req protocol.UpdateRoomRequest) (protocol.RoomView, error) {
	var out protocol.RoomView
	err := c.do(ctx, protocol.FeatureRooms, token, "POST", "/v1/room/update", req, &out, callTimeout)
	return out, err
}

// Room returns the session's room; history adds the posts of the window.
func (c *Client) Room(ctx context.Context, token string, history bool) (protocol.RoomView, error) {
	var out protocol.RoomView
	path := "/v1/room"
	if history {
		path += "?history=1"
	}
	err := c.do(ctx, protocol.FeatureRooms, token, "GET", path, nil, &out, callTimeout)
	return out, err
}

// LeaveRoom takes the session out of its room. Left is "" if it sat in none.
func (c *Client) LeaveRoom(ctx context.Context, token string) (protocol.LeaveRoomResponse, error) {
	var out protocol.LeaveRoomResponse
	err := c.do(ctx, protocol.FeatureRooms, token, "DELETE", "/v1/room", nil, &out, callTimeout)
	return out, err
}

// Post adds a post to the session's room.
func (c *Client) Post(ctx context.Context, token string, req protocol.PostRequest) (protocol.PostResponse, error) {
	var out protocol.PostResponse
	err := c.do(ctx, protocol.FeatureRooms, token, "POST", "/v1/room/posts", req, &out, callTimeout)
	return out, err
}

// quoteParam escapes a value for a quoted Content-Disposition parameter.
func quoteParam(s string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, "\\\"", "\r", "", "\n", "").Replace(s)
}

// PostWithAttachment uploads r as an attachment together with the post. The
// multipart body is streamed through a pipe, so the file never sits in memory:
// the post part comes first, then the file part with its name and media type.
func (c *Client) PostWithAttachment(ctx context.Context, token string, req protocol.PostRequest, name, mediaType string, r io.Reader) (protocol.PostResponse, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			part, err := mw.CreateFormField("post")
			if err != nil {
				return err
			}
			if err := encodeJSON(part, req); err != nil {
				return err
			}
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", `form-data; name="file"; filename="`+quoteParam(name)+`"`)
			if mediaType == "" {
				mediaType = "application/octet-stream"
			}
			h.Set("Content-Type", mediaType)
			fp, err := mw.CreatePart(h)
			if err != nil {
				return err
			}
			if _, err := io.Copy(fp, r); err != nil {
				return err
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()
	var out protocol.PostResponse
	err := c.send(ctx, protocol.FeatureRooms, token, "POST", "/v1/room/attachments", pr, mw.FormDataContentType(), &out, attachmentTimeout)
	pr.CloseWithError(err)
	return out, err
}

// FetchAttachment streams an attachment of the session's room into w and
// returns its name, size and SHA-256 as the broker states them.
func (c *Client) FetchAttachment(ctx context.Context, token string, id int64, w io.Writer) (protocol.Attachment, error) {
	ctx, cancel := context.WithTimeout(ctx, attachmentTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/v1/room/attachments/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return protocol.Attachment{}, fmt.Errorf("broker %s: %w", c.base, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	if err != nil {
		return protocol.Attachment{}, c.transportErr(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return protocol.Attachment{}, c.respError(protocol.FeatureRooms, resp, data)
	}
	name, err := url.PathUnescape(resp.Header.Get("X-Agent-Bus-Name"))
	if err != nil {
		name = resp.Header.Get("X-Agent-Bus-Name")
	}
	att := protocol.Attachment{ID: id, Name: name, SHA256: resp.Header.Get("X-Agent-Bus-Sha256"), Size: resp.ContentLength}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return protocol.Attachment{}, fmt.Errorf("broker %s: downloading attachment: %w", c.base, err)
	}
	return att, nil
}

func encodeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}
