package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type nodeDTO struct {
	ID            uuid.UUID  `json:"id"`
	ParentID      *uuid.UUID `json:"parent_id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Size          int64      `json:"size"`
	State         *string    `json:"state"`
	Error         *string    `json:"error,omitempty"`
	ProgressBytes *int64     `json:"progress_bytes,omitempty"`
	FileCount     *int64     `json:"file_count,omitempty"`
	TotalSize     *int64     `json:"total_size,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	DeletedAt     *time.Time `json:"deleted_at,omitempty"`
	PurgeAfter    *time.Time `json:"purge_after,omitempty"`
}

func scanNode(row pgx.Row) (nodeDTO, error) {
	var n nodeDTO
	err := row.Scan(&n.ID, &n.ParentID, &n.Name, &n.Kind, &n.Size, &n.State, &n.Error, &n.ProgressBytes, &n.CreatedAt, &n.DeletedAt, &n.PurgeAfter)
	return n, err
}

const nodeColumns = `id,parent_id,name,kind::text,size,CASE WHEN state='ready' AND recovery_pending THEN 'syncing' ELSE state::text END,error_message,
	CASE WHEN state='uploading' THEN COALESCE((SELECT received_size FROM upload_sessions WHERE node_id=nodes.id),0)
	WHEN state='processing' THEN COALESCE((SELECT SUM(plain_size) FROM file_chunks WHERE node_id=nodes.id),0)
	ELSE NULL END AS progress_bytes,created_at,deleted_at,purge_after`

func (s *Server) listFiles(w http.ResponseWriter, r *http.Request) {
	parent := r.URL.Query().Get("parent_id")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var rows pgx.Rows
	var err error
	if q != "" {
		rows, err = s.DB.Query(r.Context(), `SELECT `+nodeColumns+` FROM nodes WHERE deleted_at IS NULL AND name ILIKE '%'||$1||'%' ORDER BY kind DESC,lower(name) LIMIT 200`, q)
	} else if parent == "" {
		rows, err = s.DB.Query(r.Context(), `SELECT `+nodeColumns+` FROM nodes WHERE parent_id IS NULL AND deleted_at IS NULL ORDER BY kind DESC,lower(name)`)
	} else {
		id, parseErr := uuid.Parse(parent)
		if parseErr != nil {
			problem(w, 400, "invalid parent_id")
			return
		}
		rows, err = s.DB.Query(r.Context(), `SELECT `+nodeColumns+` FROM nodes WHERE parent_id=$1 AND deleted_at IS NULL ORDER BY kind DESC,lower(name)`, id)
	}
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer rows.Close()
	items := []nodeDTO{}
	folderIDs := []uuid.UUID{}
	for rows.Next() {
		n, e := scanNode(rows)
		if e != nil {
			problem(w, 500, "cannot read files")
			return
		}
		if n.Kind == "folder" {
			folderIDs = append(folderIDs, n.ID)
		}
		items = append(items, n)
	}
	if rows.Err() != nil {
		problem(w, 500, "cannot read files")
		return
	}
	rows.Close()
	if len(folderIDs) > 0 {
		counts, err := s.DB.Query(r.Context(), `WITH RECURSIVE folder_tree AS (
			SELECT id AS folder_id,id AS node_id FROM nodes WHERE id=ANY($1::uuid[]) AND kind='folder' AND deleted_at IS NULL
			UNION ALL
			SELECT folder_tree.folder_id,n.id FROM nodes n JOIN folder_tree ON n.parent_id=folder_tree.node_id
			WHERE n.kind='folder' AND n.deleted_at IS NULL
		) SELECT folder_tree.folder_id,COUNT(f.id),COALESCE(SUM(f.size),0)::bigint
		FROM folder_tree LEFT JOIN nodes f ON f.parent_id=folder_tree.node_id AND f.kind='file' AND f.deleted_at IS NULL
		GROUP BY folder_tree.folder_id`, folderIDs)
		if err != nil {
			problem(w, 500, "cannot count folder contents")
			return
		}
		defer counts.Close()
		totals := map[uuid.UUID][2]int64{}
		for counts.Next() {
			var id uuid.UUID
			var count, size int64
			if err := counts.Scan(&id, &count, &size); err != nil {
				problem(w, 500, "cannot count folder contents")
				return
			}
			totals[id] = [2]int64{count, size}
		}
		if counts.Err() != nil {
			problem(w, 500, "cannot count folder contents")
			return
		}
		for i := range items {
			if items[i].Kind == "folder" {
				total := totals[items[i].ID]
				count, size := total[0], total[1]
				items[i].FileCount = &count
				items[i].TotalSize = &size
			}
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

const visibleFolders = `WITH RECURSIVE folders AS (
	SELECT id,parent_id,name::text AS path FROM nodes WHERE kind='folder' AND parent_id IS NULL AND deleted_at IS NULL
	UNION ALL
	SELECT n.id,n.parent_id,folders.path || ' / ' || n.name FROM nodes n JOIN folders ON n.parent_id=folders.id
	WHERE n.kind='folder' AND n.deleted_at IS NULL
)`

type folderDTO struct {
	ID       uuid.UUID  `json:"id"`
	ParentID *uuid.UUID `json:"parent_id"`
	Path     string     `json:"path"`
}

func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), visibleFolders+` SELECT id,parent_id,path FROM folders ORDER BY lower(path)`)
	if err != nil {
		problem(w, 500, "cannot list folders")
		return
	}
	defer rows.Close()
	items := []folderDTO{}
	for rows.Next() {
		var folder folderDTO
		if err := rows.Scan(&folder.ID, &folder.ParentID, &folder.Path); err != nil {
			problem(w, 500, "cannot list folders")
			return
		}
		items = append(items, folder)
	}
	if rows.Err() != nil {
		problem(w, 500, "cannot list folders")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) moveFile(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid file id")
		return
	}
	var in struct {
		ParentID *uuid.UUID `json:"parent_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var name string
	var oldParent *uuid.UUID
	if err := s.DB.QueryRow(r.Context(), `SELECT name,parent_id FROM nodes WHERE id=$1 AND kind='file' AND deleted_at IS NULL`, id).Scan(&name, &oldParent); err != nil {
		problem(w, 404, "file not found")
		return
	}
	if (oldParent == nil && in.ParentID == nil) || (oldParent != nil && in.ParentID != nil && *oldParent == *in.ParentID) {
		problem(w, 409, "file is already in this folder")
		return
	}
	if in.ParentID != nil {
		var valid bool
		if err := s.DB.QueryRow(r.Context(), visibleFolders+` SELECT EXISTS(SELECT 1 FROM folders WHERE id=$1)`, in.ParentID).Scan(&valid); err != nil {
			problem(w, 500, "cannot validate destination folder")
			return
		}
		if !valid {
			problem(w, 400, "destination folder does not exist")
			return
		}
	}
	var exists bool
	if err := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM nodes WHERE parent_id IS NOT DISTINCT FROM $1 AND lower(name)=lower($2) AND deleted_at IS NULL)`, in.ParentID, name).Scan(&exists); err != nil {
		problem(w, 500, "cannot check destination folder")
		return
	}
	if exists {
		problem(w, 409, "a file or folder with this name already exists in the destination")
		return
	}
	n, err := scanNode(s.DB.QueryRow(r.Context(), `UPDATE nodes SET parent_id=$2,updated_at=now() WHERE id=$1 AND kind='file' AND deleted_at IS NULL RETURNING `+nodeColumns, id, in.ParentID))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			problem(w, 409, "a file or folder with this name already exists in the destination")
		} else {
			problem(w, 500, "cannot move file")
		}
		return
	}
	writeJSON(w, 200, n)
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string
		ParentID *uuid.UUID `json:"parent_id"`
	}
	if !decodeJSON(w, r, &in) {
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
	n, err := scanNode(s.DB.QueryRow(r.Context(), `INSERT INTO nodes(id,parent_id,name,kind) VALUES($1,$2,$3,'folder') RETURNING `+nodeColumns, uuid.New(), in.ParentID, name))
	if err != nil {
		problem(w, 500, "cannot create folder")
		return
	}
	writeJSON(w, 201, n)
}

func (s *Server) renameNode(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid id")
		return
	}
	var in struct{ Name string }
	if !decodeJSON(w, r, &in) {
		return
	}
	var parent *uuid.UUID
	if err := s.DB.QueryRow(r.Context(), `SELECT parent_id FROM nodes WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&parent); err != nil {
		problem(w, 404, "file not found")
		return
	}
	name, err := s.uniqueNameExcluding(r.Context(), parent, in.Name, id)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	n, err := scanNode(s.DB.QueryRow(r.Context(), `UPDATE nodes SET name=$2,updated_at=now() WHERE id=$1 RETURNING `+nodeColumns, id, name))
	if err != nil {
		problem(w, 500, "cannot rename")
		return
	}
	writeJSON(w, 200, n)
}

func (s *Server) trashNode(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid id")
		return
	}
	tag, err := s.DB.Exec(r.Context(), `UPDATE nodes SET deleted_at=now(),purge_after=now()+$2::interval,updated_at=now() WHERE id=$1 AND deleted_at IS NULL`, id, fmt.Sprintf("%d days", int(s.Config.TrashRetention/(24*time.Hour))))
	if err != nil || tag.RowsAffected() == 0 {
		problem(w, 404, "file not found")
		return
	}
	w.WriteHeader(204)
}
func (s *Server) restoreNode(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		problem(w, 400, "invalid id")
		return
	}
	var parent *uuid.UUID
	var oldName string
	if err := s.DB.QueryRow(r.Context(), `SELECT parent_id,name FROM nodes WHERE id=$1 AND deleted_at IS NOT NULL AND purge_after>now()`, id).Scan(&parent, &oldName); err != nil {
		problem(w, 404, "trash item not found")
		return
	}
	name, _ := s.uniqueNameExcluding(r.Context(), parent, oldName, id)
	n, err := scanNode(s.DB.QueryRow(r.Context(), `UPDATE nodes SET name=$2,deleted_at=NULL,purge_after=NULL,updated_at=now() WHERE id=$1 AND deleted_at IS NOT NULL AND purge_after>now() RETURNING `+nodeColumns, id, name))
	if err != nil {
		problem(w, 404, "trash item not found")
		return
	}
	writeJSON(w, 200, n)
}
func (s *Server) listTrash(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT `+nodeColumns+` FROM nodes WHERE deleted_at IS NOT NULL AND purge_after>now() AND (parent_id IS NULL OR NOT EXISTS(SELECT 1 FROM nodes p WHERE p.id=nodes.parent_id AND p.deleted_at IS NOT NULL)) ORDER BY deleted_at DESC`)
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	defer rows.Close()
	items := []nodeDTO{}
	for rows.Next() {
		n, e := scanNode(rows)
		if e == nil {
			items = append(items, n)
		}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) uniqueName(ctx context.Context, parent *uuid.UUID, name string) (string, error) {
	return s.uniqueNameExcluding(ctx, parent, name, uuid.Nil)
}

func (s *Server) validateParent(ctx context.Context, parent *uuid.UUID) error {
	if parent == nil {
		return nil
	}
	var valid bool
	if err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE id=$1 AND kind='folder' AND deleted_at IS NULL)`, parent).Scan(&valid); err != nil {
		return errors.New("cannot validate parent folder")
	}
	if !valid {
		return errors.New("parent folder does not exist")
	}
	return nil
}

func (s *Server) uniqueNameExcluding(ctx context.Context, parent *uuid.UUID, name string, exclude uuid.UUID) (string, error) {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New("invalid file name")
	}
	stem, ext := name, ""
	if dot := strings.LastIndex(name, "."); dot > 0 {
		stem, ext = name[:dot], name[dot:]
	}
	candidate := name
	for i := 0; i < 10000; i++ {
		var exists bool
		err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM nodes WHERE parent_id IS NOT DISTINCT FROM $1 AND lower(name)=lower($2) AND deleted_at IS NULL AND id<>$3)`, parent, candidate, exclude).Scan(&exists)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s (%d)%s", stem, i+1, ext)
	}
	return "", errors.New("too many files with the same name")
}
