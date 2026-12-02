package httpapi

import (
	"net/http"
	"strings"

	"github.com/bryu234/pentaract-v2/internal/cryptostore"
	"github.com/bryu234/pentaract-v2/internal/telegram"
	"github.com/jackc/pgx/v5"
)

func (s *Server) getTelegramSettings(w http.ResponseWriter, r *http.Request) {
	var name, username string
	var chatID, botID int64
	err := s.DB.QueryRow(r.Context(), `SELECT storage_name,chat_id,bot_user_id,bot_username FROM telegram_settings WHERE id=1`).Scan(&name, &chatID, &botID, &username)
	if err == pgx.ErrNoRows {
		writeJSON(w, 200, map[string]bool{"configured": false})
		return
	}
	if err != nil {
		problem(w, 500, "database error")
		return
	}
	writeJSON(w, 200, map[string]any{"configured": true, "storage_name": name, "chat_id": chatID, "bot_id": botID, "bot_username": username})
}

func (s *Server) putTelegramSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StorageName string `json:"storage_name"`
		ChatID      int64  `json:"chat_id"`
		BotToken    string `json:"bot_token"`
		LogoutCloud bool   `json:"logout_cloud"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.ChatID >= 0 || in.BotToken == "" {
		problem(w, 400, "negative chat_id and bot_token are required")
		return
	}
	if in.LogoutCloud {
		if err := telegram.CloudLogout(r.Context(), in.BotToken); err != nil {
			problem(w, 502, err.Error())
			return
		}
	}
	bot, err := s.Telegram.GetMe(r.Context(), in.BotToken)
	if err != nil {
		problem(w, 502, err.Error())
		return
	}
	chat, err := s.Telegram.GetChat(r.Context(), in.BotToken, in.ChatID)
	if err != nil {
		problem(w, 502, err.Error())
		return
	}
	var incompatible bool
	if err = s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM telegram_settings WHERE (chat_id<>$1 OR bot_user_id<>$2) AND EXISTS(SELECT 1 FROM nodes))`, in.ChatID, bot.ID).Scan(&incompatible); err != nil {
		problem(w, 500, "cannot check storage identity")
		return
	}
	if incompatible {
		problem(w, 409, "Cannot change bot or channel while storage contains files")
		return
	}
	sealed, err := cryptostore.SealSecret(s.MasterKey, []byte(in.BotToken))
	if err != nil {
		problem(w, 500, "cannot encrypt bot token")
		return
	}
	name := strings.TrimSpace(in.StorageName)
	if name == "" {
		name = chat.Title
	}
	_, err = s.DB.Exec(r.Context(), `INSERT INTO telegram_settings(id,storage_name,chat_id,bot_user_id,bot_username,bot_token_enc) VALUES(1,$1,$2,$3,$4,$5) ON CONFLICT(id) DO UPDATE SET storage_name=excluded.storage_name,chat_id=excluded.chat_id,bot_user_id=excluded.bot_user_id,bot_username=excluded.bot_username,bot_token_enc=excluded.bot_token_enc,updated_at=now()`, name, chat.ID, bot.ID, bot.Username, sealed)
	if err != nil {
		problem(w, 500, "cannot save Telegram settings")
		return
	}
	writeJSON(w, 200, map[string]any{"storage_name": name, "chat_id": chat.ID, "bot_username": bot.Username})
}
