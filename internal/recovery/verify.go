package recovery

import (
	"bytes"
	"context"
	"errors"
	"os"

	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/bryu234/pentaract-v2/internal/database"
	"github.com/bryu234/pentaract-v2/internal/telegram"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeebo/blake3"
)

// Verify imports the real pinned catalog into an explicitly supplied empty DB,
// then authenticates and hashes at most two files no larger than 5 MiB each.
func Verify(ctx context.Context, source, target *pgxpool.Pool, tg *telegram.Client, key []byte) error {
	var chat int64
	var enc []byte
	if e := source.QueryRow(ctx, `SELECT chat_id,bot_token_enc FROM telegram_settings WHERE id=1`).Scan(&chat, &enc); e != nil {
		return e
	}
	token, e := cryptostore.OpenSecret(key, enc)
	if e != nil {
		return e
	}
	path, e := tg.CatalogFile(ctx, string(token), chat)
	if e != nil {
		return e
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	c, e := Decode(b, key)
	if e != nil {
		return e
	}
	if c.ChatID != chat {
		return errors.New("wrong catalog chat")
	}
	if e = database.Migrate(ctx, target); e != nil {
		return e
	}
	if e = Restore(ctx, target, c, key, string(token), tg); e != nil {
		return e
	}
	var before, after int64
	if e = source.QueryRow(ctx, `SELECT count(*) FROM nodes WHERE kind='folder' OR state='ready'`).Scan(&before); e != nil {
		return e
	}
	if e = target.QueryRow(ctx, `SELECT count(*) FROM nodes`).Scan(&after); e != nil {
		return e
	}
	if before != after {
		return errors.New("catalog record count mismatch")
	}
	files, err := verificationSamples(ctx, target)
	if err != nil {
		return err
	}
	for _, sample := range files {
		if err := verifySample(ctx, target, tg, string(token), key, sample); err != nil {
			return err
		}
	}
	return nil
}

type verificationSample struct {
	id        uuid.UUID
	size      int64
	key, hash []byte
}

func verificationSamples(ctx context.Context, target *pgxpool.Pool) ([]verificationSample, error) {
	rows, err := target.Query(ctx, `SELECT id,size,wrapped_key,plain_hash FROM nodes WHERE state='ready' AND size<=5242880 ORDER BY size LIMIT 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var files []verificationSample
	for rows.Next() {
		var sample verificationSample
		if err := rows.Scan(&sample.id, &sample.size, &sample.key, &sample.hash); err != nil {
			return nil, err
		}
		files = append(files, sample)
	}
	return files, rows.Err()
}

func verifySample(ctx context.Context, target *pgxpool.Pool, tg *telegram.Client, token string, key []byte, sample verificationSample) error {
	plainKey, err := cryptostore.OpenSecret(key, sample.key)
	if err != nil {
		return err
	}
	chunks, err := target.Query(ctx, `SELECT position,plain_offset,telegram_file_id,cipher_hash FROM file_chunks WHERE node_id=$1 ORDER BY position`, sample.id)
	if err != nil {
		return err
	}
	defer chunks.Close()

	digest := blake3.New()
	for chunks.Next() {
		var position int
		var offset int64
		var id string
		var hash []byte
		if err := chunks.Scan(&position, &offset, &id, &hash); err != nil {
			return err
		}
		path, err := tg.ResolveFile(ctx, token, id)
		if err != nil {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		err = cryptostore.DecryptChunk(input, digest, plainKey, sample.id, position, hash, offset, 0, sample.size-1)
		input.Close()
		if err != nil {
			return err
		}
	}
	if err := chunks.Err(); err != nil {
		return err
	}
	if !bytes.Equal(digest.Sum(nil), sample.hash) {
		return errors.New("restored file checksum mismatch")
	}
	return nil
}
