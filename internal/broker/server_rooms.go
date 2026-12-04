package broker

import (
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

func (s *Server) roomJoin(w http.ResponseWriter, r *http.Request, session int64) {
	var req protocol.JoinRoomRequest
	if !s.decode(w, r, &req) {
		return
	}
	view, replaced, err := s.store.JoinRoom(r.Context(), session, req)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	if replaced != 0 {
		s.tracker.Forget(replaced)
	}
	s.writeJSON(w, http.StatusOK, view)
}

func (s *Server) roomUpdate(w http.ResponseWriter, r *http.Request, session int64) {
	var req protocol.UpdateRoomRequest
	if !s.decode(w, r, &req) {
		return
	}
	view, err := s.store.UpdateRoom(r.Context(), session, req)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, view)
}

func (s *Server) roomGet(w http.ResponseWriter, r *http.Request, session int64) {
	h := r.URL.Query().Get("history")
	view, err := s.store.Room(r.Context(), session, h == "1" || h == "true")
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, view)
}

func (s *Server) roomLeave(w http.ResponseWriter, r *http.Request, session int64) {
	left, err := s.store.LeaveRoom(r.Context(), session)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusOK, protocol.LeaveRoomResponse{Left: left})
}

func (s *Server) roomPost(w http.ResponseWriter, r *http.Request, session int64) {
	var req protocol.PostRequest
	if !s.decode(w, r, &req) {
		return
	}
	id, err := s.store.Post(r.Context(), session, req)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, protocol.PostResponse{ID: id})
}

// attachSlack is how far the multipart framing and the post part may push an
// upload past the file limit.
const attachSlack = 1 << 20

// roomAttach takes a multipart upload: the post part first, then the file
// (R12). The seat is checked before the file is read.
func (s *Server) roomAttach(w http.ResponseWriter, r *http.Request, session int64) {
	if s.store.attachDir == "" {
		s.writeErr(w, r, ErrUploadsDisabled)
		return
	}
	max := s.store.maxAttach
	r.Body = http.MaxBytesReader(w, r.Body, max+attachSlack)
	mr, err := r.MultipartReader()
	if err != nil {
		s.writeErr(w, r, badRequest("expected a multipart/form-data body"))
		return
	}
	part, err := mr.NextPart()
	if err != nil || part.FormName() != "post" {
		s.writeErr(w, r, badRequest("the first part must be the post JSON, named post"))
		return
	}
	raw, err := io.ReadAll(io.LimitReader(part, protocol.MaxBodyBytes+1))
	if err != nil {
		s.writeErr(w, r, s.uploadReadErr(err))
		return
	}
	if len(raw) > protocol.MaxBodyBytes {
		s.writeErr(w, r, errTooLarge())
		return
	}
	var req protocol.PostRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeErr(w, r, badRequest("malformed JSON in the post part"))
		return
	}
	if err := s.store.CheckPost(r.Context(), session, req); err != nil {
		s.writeErr(w, r, err)
		return
	}
	file, err := mr.NextPart()
	if err != nil || file.FormName() != "file" {
		s.writeErr(w, r, badRequest("the second part must be the file, named file"))
		return
	}
	name := filepath.Base(file.FileName())
	if file.FileName() == "" || !validAttachmentName(name) {
		s.writeErr(w, r, badRequest("the attachment name must be 1 to 255 bytes of UTF-8 without control characters"))
		return
	}
	tmp, size, sha, err := receiveFile(file, s.store.attachDir, max)
	if err != nil {
		s.writeErr(w, r, s.uploadReadErr(err))
		return
	}
	postID, attID, err := s.store.AttachPost(r.Context(), session, req, tmp, name, file.Header.Get("Content-Type"), size, sha)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.writeJSON(w, http.StatusAccepted, protocol.PostResponse{ID: postID, AttachmentID: attID})
}

// uploadReadErr maps a failure to read the upload body.
func (s *Server) uploadReadErr(err error) error {
	var be *Error
	if errors.As(err, &be) {
		return err
	}
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		return errFileTooLarge(s.store.maxAttach)
	}
	if errors.Is(err, multipart.ErrMessageTooLarge) || errors.Is(err, io.ErrUnexpectedEOF) {
		return badRequest("the upload body is malformed or was cut short")
	}
	return err
}

// roomDownload streams an attachment of the caller's room (R12).
func (s *Server) roomDownload(w http.ResponseWriter, r *http.Request, session int64) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeErr(w, r, ErrNoSuchAttachment)
		return
	}
	att, f, err := s.store.OpenAttachment(r.Context(), session, id)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.FormatInt(att.Size, 10))
	h.Set("X-Agent-Bus-Name", url.PathEscape(att.Name))
	h.Set("X-Agent-Bus-Sha256", att.SHA256)
	w.WriteHeader(http.StatusOK)
	io.Copy(w, f)
}
