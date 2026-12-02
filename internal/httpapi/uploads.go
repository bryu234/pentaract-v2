package httpapi

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) createUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string
		ParentID *uuid.UUID `json:"parent_id"`
		Size     int64
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Size < 0 {
		problem(w, 400, "size must not be negative")
		return
	}
	if err := s.validateParent(r.Context(), in.ParentID); err != nil {
		problem(w, 400, err.Error())
		return
	}
	name, err := s.uniqueName(r.Context(), in.ParentID, in.Name)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	nodeID, uploadID := uuid.New(), uuid.New()
	key, err := cryptostore.RandomKey()
	if err != nil {
		problem(w, 500, "cannot create encryption key")
		return
	}
	wrapped, err := cryptostore.SealSecret(s.MasterKey, key)
	if err != nil {
		problem(w, 500, "cannot protect encryption key")
		return
	}
	tempPath := filepath.Join(s.Config.DataDir, "uploads", uploadID.String()+".upload")
	file, err := os.OpenFile(tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		problem(w, 500, "cannot create temporary upload")
		return
	}
	file.Close()
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		_ = os.Remove(tempPath)
		problem(w, 500, "database error")
		return
	}
	defer tx.Rollback(r.Context())
	_, err = tx.Exec(r.Context(), `INSERT INTO nodes(id,parent_id,name,kind,size,state,wrapped_key) VALUES($1,$2,$3,'file',$4,'uploading',$5)`, nodeID, in.ParentID, name, in.Size, wrapped)
	if err == nil {
		_, err = tx.Exec(r.Context(), `INSERT INTO upload_sessions(id,node_id,temp_path,expected_size,expires_at) VALUES($1,$2,$3,$4,now()+interval '7 days')`, uploadID, nodeID, tempPath, in.Size)
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		_ = os.Remove(tempPath)
		problem(w, 500, "cannot create upload")
		return
	}
	w.Header().Set("Location", "/api/v1/uploads/"+uploadID.String())
	writeJSON(w, 201, map[string]any{"upload_id": uploadID, "node_id": nodeID, "name": name, "offset": 0, "size": in.Size})
}

func (s *Server) uploadStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid upload id")
		return
	}
	var offset, size int64
	var state string
	err = s.DB.QueryRow(r.Context(), `SELECT u.received_size,u.expected_size,n.state::text FROM upload_sessions u JOIN nodes n ON n.id=u.node_id WHERE u.id=$1`, id).Scan(&offset, &size, &state)
	if err != nil {
		problem(w, 404, "upload not found")
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Upload-State", state)
	w.WriteHeader(204)
}

func (s *Server) appendUpload(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid upload id")
		return
	}
	provided, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil {
		problem(w, 400, "Upload-Offset header is required")
		return
	}
	var path string
	var current, total int64
	err = s.DB.QueryRow(r.Context(), `SELECT temp_path,received_size,expected_size FROM upload_sessions WHERE id=$1 AND expires_at>now()`, id).Scan(&path, &current, &total)
	if err != nil {
		problem(w, 404, "upload not found")
		return
	}
	if provided != current {
		w.Header().Set("Upload-Offset", strconv.FormatInt(current, 10))
		problem(w, 409, "upload offset mismatch")
		return
	}
	remaining := total - current
	reader := http.MaxBytesReader(w, r.Body, remaining)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		problem(w, 500, "cannot open upload")
		return
	}
	written, copyErr := io.Copy(file, reader)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		problem(w, 400, "cannot append upload data")
		return
	}
	current += written
	_, err = s.DB.Exec(r.Context(), `UPDATE upload_sessions SET received_size=$2,updated_at=now(),expires_at=now()+interval '7 days' WHERE id=$1`, id, current)
	if err != nil {
		problem(w, 500, "cannot update upload")
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(current, 10))
	w.WriteHeader(204)
}

func (s *Server) completeUpload(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid upload id")
		return
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE nodes SET state='queued',updated_at=now() WHERE id=(SELECT node_id FROM upload_sessions WHERE id=$1 AND received_size=expected_size) AND state='uploading'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		problem(w, 409, "upload is incomplete or already finalized")
		return
	}
	writeJSON(w, 202, map[string]string{"status": "queued"})
}
func (s *Server) retryUpload(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid upload id")
		return
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE nodes SET state='queued',error_message=NULL,updated_at=now() WHERE id=(SELECT node_id FROM upload_sessions WHERE id=$1) AND state='failed'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		problem(w, 409, "upload cannot be retried")
		return
	}
	writeJSON(w, 202, map[string]string{"status": "queued"})
}
