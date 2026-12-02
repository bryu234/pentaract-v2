package recovery

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/bryu234/pentaract-v2/internal/database"
	"github.com/bryu234/pentaract-v2/internal/telegram"
	"github.com/google/uuid"
	"github.com/zeebo/blake3"
)

func TestPublicationAndImport(t *testing.T) {
	url := os.Getenv("RECOVERY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("isolated PostgreSQL required")
	}
	ctx := context.Background()
	db, e := database.Open(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = database.Migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	key, _ := cryptostore.RandomKey()
	sealed, _ := cryptostore.SealSecret(key, []byte("test"))
	_, e = db.Exec(ctx, `INSERT INTO telegram_settings(id,storage_name,chat_id,bot_user_id,bot_username,bot_token_enc) VALUES(1,'Test',-100,123,'test',$1);`, sealed)
	if e != nil {
		t.Fatal(e)
	}
	fileID := uuid.New()
	fileKey, e := cryptostore.RandomKey()
	if e != nil {
		t.Fatal(e)
	}
	content := []byte("recovery verification fixture")
	var encrypted bytes.Buffer
	chunk, e := cryptostore.EncryptChunk(bytes.NewReader(content), &encrypted, fileKey, fileID, 0, int64(len(content)))
	if e != nil {
		t.Fatal(e)
	}
	wrappedKey, e := cryptostore.SealSecret(key, fileKey)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `INSERT INTO nodes(id,name,kind,state,size,wrapped_key,plain_hash,recovery_pending) VALUES($1,'sample.txt','file','ready',$2,$3,$4,true)`, fileID, chunk.PlainSize, wrappedKey, chunk.PlainHash); e != nil {
		t.Fatal(e)
	}
	emptyHash := blake3.Sum256(nil)
	if _, e = db.Exec(ctx, `INSERT INTO nodes(id,name,kind,state,size,wrapped_key,plain_hash,recovery_pending) VALUES($1,'empty','file','ready',0,$2,$3,true)`, uuid.New(), wrappedKey, emptyHash[:]); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `INSERT INTO file_chunks(id,node_id,position,plain_offset,plain_size,cipher_size,nonce_prefix,plain_hash,cipher_hash,telegram_file_id,telegram_file_unique_id,telegram_message_id) VALUES($1,$2,0,0,$3,$4,$5,$6,$7,'sample','sample',1)`, uuid.New(), fileID, chunk.PlainSize, chunk.CipherSize, chunk.NoncePrefix, chunk.PlainHash, chunk.CipherHash); e != nil {
		t.Fatal(e)
	}

	// ResolveFile accepts paths only inside the shared Bot API directory.
	const botData = "/var/lib/telegram-bot-api"
	if e = os.MkdirAll(botData, 0700); e != nil {
		t.Fatal(e)
	}
	fixture, e := os.MkdirTemp(botData, "recovery-fixture-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.RemoveAll(fixture) })
	samplePath, catalogPath := filepath.Join(fixture, "chunk"), filepath.Join(fixture, "catalog")
	if e := os.WriteFile(samplePath, encrypted.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}

	shared := t.TempDir()
	os.Mkdir(filepath.Join(shared, "outbox"), 0700)
	var failPin atomic.Bool
	var sampleDownloads atomic.Int32
	failPin.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		result := any(true)
		ok := true
		switch {
		case strings.HasSuffix(r.URL.Path, "sendDocument"):
			data, err := os.ReadFile(strings.TrimPrefix(r.Form.Get("document"), "file://"))
			if err == nil {
				err = os.WriteFile(catalogPath, data, 0600)
			}
			if err != nil {
				t.Error(err)
				ok = false
			}
			result = map[string]any{"message_id": 1, "document": map[string]any{"file_id": "catalog"}}
		case strings.HasSuffix(r.URL.Path, "pinChatMessage"):
			ok = !failPin.Load()
		case strings.HasSuffix(r.URL.Path, "getMe"):
			result = map[string]any{"id": 123, "username": "test"}
		case strings.HasSuffix(r.URL.Path, "getChat"):
			result = map[string]any{"id": -100, "pinned_message": map[string]any{
				"caption": "pentaract-v2:recovery:1", "document": map[string]string{"file_id": "catalog"},
			}}
		case strings.HasSuffix(r.URL.Path, "getFile"):
			switch r.Form.Get("file_id") {
			case "catalog":
				result = map[string]string{"file_path": catalogPath}
			case "sample":
				sampleDownloads.Add(1)
				result = map[string]string{"file_path": samplePath}
			default:
				ok = false
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": ok, "result": result, "error_code": 400, "description": "test"})
	}))
	defer srv.Close()
	tg := telegram.New(srv.URL)
	if e = Publish(ctx, db, tg, key, shared); e == nil {
		t.Fatal("expected pin failure")
	}
	var pending bool
	if e = db.QueryRow(ctx, `SELECT bool_and(recovery_pending) FROM nodes`).Scan(&pending); e != nil {
		t.Fatal(e)
	}
	if !pending {
		t.Fatal("premature ready")
	}
	failPin.Store(false)
	if e = Publish(ctx, db, tg, key, shared); e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow(ctx, `SELECT bool_or(recovery_pending) FROM nodes`).Scan(&pending); e != nil {
		t.Fatal(e)
	}
	if pending {
		t.Fatal("pending after publication")
	}
	data, e := os.ReadFile(catalogPath)
	if e != nil {
		t.Fatal(e)
	}
	c, e := Decode(data, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `CREATE DATABASE recovery_import`); e != nil {
		t.Fatal(e)
	}
	target, e := database.Open(ctx, strings.TrimSuffix(url, "/postgres")+"/recovery_import")
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	if e = Verify(ctx, db, target, tg, key); e != nil {
		t.Fatal(e)
	}
	if sampleDownloads.Load() != 1 {
		t.Fatalf("downloaded %d verification samples; want 1", sampleDownloads.Load())
	}
	var paused bool
	target.QueryRow(ctx, `SELECT paused FROM recovery_status`).Scan(&paused)
	if !paused {
		t.Fatal("not paused")
	}
	if e = Restore(ctx, target, c, key, "test", tg); e == nil {
		t.Fatal("import overwrote database")
	}
}
