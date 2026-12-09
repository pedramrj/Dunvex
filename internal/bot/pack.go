package bot

import (
	"strconv"
	"time"

	"github.com/pedramrj/dunvex/internal/store"
)

// The emergency pack (Settings › Subscription): a linked user asks for it
// with the button on their card and gets it as a file in the chat, in the
// bot's language.

// packGap is how long a chat waits between two packs: each is built afresh.
const packGap = time.Minute

// packRow is the pack's button for u's card: nil when they get no pack (it
// is off, or their data or time has run out, or they are disabled).
func (b *Bot) packRow(u *store.User) []button {
	if b.d.Emergency == nil || b.d.St.GetSetting("sub_emergency", "true") == "false" { // the server's emergencySetting
		return nil
	}
	switch u.Status(time.Now().Unix()) {
	case store.StatusLimited, store.StatusExpired, store.StatusDisabled:
		return nil
	}
	return []button{{Text: b.t("b_pack"), Data: "em"}}
}

// sendPack sends u's emergency pack to the chat.
func (b *Bot) sendPack(chat int64, u *store.User) {
	if b.d.Emergency == nil {
		return
	}
	b.mu.Lock()
	wait := time.Since(b.packSent[chat]) < packGap
	if !wait {
		b.packSent[chat] = time.Now()
	}
	lang := b.lang
	b.mu.Unlock()
	if u != nil && u.Lang != "" {
		lang = u.Lang // the language the user picked on their page
	}
	if wait {
		b.send(chat, b.t("pack_wait"), nil)
		return
	}
	name, data, ok := b.d.Emergency(u, lang)
	if !ok {
		b.send(chat, b.t("pack_none"), nil)
		return
	}
	fields := map[string]string{"chat_id": strconv.FormatInt(chat, 10), "caption": b.t("pack_caption"), "parse_mode": "HTML"}
	if err := b.upload("sendDocument", fields, "document", name, data); err != nil {
		b.send(chat, "⚠️ "+esc(err.Error()), nil)
	}
}
