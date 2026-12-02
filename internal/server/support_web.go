package server

// Support on the subscription page: a person writes to support from their
// own page, without Telegram. Each subscription has one web conversation; it
// lands in the panel's Support inbox beside the Telegram ones, and the
// answers come back to the page. The person never sees which admin answered.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pedramrj/dunvex/internal/bot"
	"github.com/pedramrj/dunvex/internal/store"
)

// webMessage is a support message as the person sees it.
type webMessage struct {
	ID       int64  `json:"id"`
	At       int64  `json:"at"`
	Staff    bool   `json:"staff"`
	Text     string `json:"text"`
	Photo    string `json:"photo,omitempty"` // its address on the page
	Seen     bool   `json:"seen"`
	Answered bool   `json:"answered"`
}

// webSupportInfo is what the page shows above the conversation.
type webSupportInfo struct {
	Note   string
	MaxLen int
}

// webSupportFor is the page's support section (nil when support is off).
func (s *Server) webSupportFor() *webSupportInfo {
	set := bot.LoadSupport(s.St)
	if !set.On {
		return nil
	}
	return &webSupportInfo{Note: set.Note, MaxLen: set.MaxLen}
}

// webSupport lists the person's conversation (GET) or adds a message (POST {"text"}).
func (s *Server) webSupport(w http.ResponseWriter, r *http.Request, u *store.User) {
	set := bot.LoadSupport(s.St)
	if !set.On {
		writeJSON(w, 404, map[string]any{"error": "support is off", "code": "off"})
		return
	}
	chat := store.WebSupportChat(u.ID)
	switch r.Method {
	case http.MethodGet:
		out := []webMessage{}
		if th, err := s.St.SupportThreadByChat(chat); err == nil {
			msgs, _, err := s.St.SupportMessages(th.ID, 0, 60)
			if err != nil {
				fail(w, 500, err.Error())
				return
			}
			for _, m := range msgs {
				v := webMessage{ID: m.ID, At: m.At, Staff: m.Staff, Text: m.Text, Seen: m.Seen, Answered: m.Answered}
				if m.Photo != "" {
					v.Photo = "support-photo?name=" + m.Photo
				}
				out = append(out, v)
			}
		}
		writeJSON(w, 200, map[string]any{"messages": out, "maxLen": set.MaxLen})
	case http.MethodPost:
		var in struct {
			Text string `json:"text"`
		}
		if err := readJSON(r, &in); err != nil {
			writeJSON(w, 400, map[string]any{"error": "bad request", "code": "bad"})
			return
		}
		text := strings.TrimSpace(in.Text)
		switch {
		case text == "":
			writeJSON(w, 400, map[string]any{"error": "write a message first", "code": "empty"})
			return
		case set.MaxLen > 0 && utf8.RuneCountInString(text) > set.MaxLen:
			writeJSON(w, 400, map[string]any{"error": "the message is too long", "code": "long", "max": set.MaxLen})
			return
		}
		now := time.Now()
		if !s.allow("websupport:"+clientIP(r), 40, time.Hour) ||
			(set.Rate > 0 && s.St.SupportSentSince(chat, now.Unix()-3600) >= set.Rate) {
			writeJSON(w, 429, map[string]any{"error": "too many messages; write again a little later", "code": "rate"})
			return
		}
		th, m, err := s.St.SupportIncoming(store.SupportIn{Chat: chat, UserID: u.ID, OwnerID: u.OwnerID, Name: u.Name, Text: text, At: now.Unix()})
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		preview := []rune(strings.Join(strings.Fields(text), " "))
		if len(preview) > 120 {
			preview = append(preview[:120], '…')
		}
		s.St.Log("support", "%s wrote to support on the subscription page: %s", u.Name, string(preview))
		if sp := s.supporter(); sp != nil {
			go sp.SupportAlert(th, m, u)
		}
		writeJSON(w, 200, webMessage{ID: m.ID, At: m.At, Text: m.Text})
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(w, 405, "GET or POST")
	}
}

// webSupportPhoto serves a picture an admin sent in the person's own conversation.
func (s *Server) webSupportPhoto(w http.ResponseWriter, r *http.Request, u *store.User) {
	name := r.URL.Query().Get("name")
	th, err := s.St.SupportThreadByChat(store.WebSupportChat(u.ID))
	if err != nil || name == "" || filepath.Base(name) != name || strings.HasPrefix(name, ".") {
		decoy(w)
		return
	}
	if tid, err := s.St.SupportPhotoThread(name); err != nil || tid != th.ID {
		decoy(w)
		return
	}
	data, err := os.ReadFile(filepath.Join(s.SupportDir(), name))
	if err != nil {
		decoy(w)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Write(data)
}
