package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const (
	defaultMessageLimit = 50
	maxTextRunes        = 4000
	truncatedSuffix     = " [truncated]"

	typeText  = 0
	typeVoice = 3
	typeLink  = 7 // text containing a link, with its preview; always has text
)

// Message kinds.
const (
	KindText  = "text"
	KindVoice = "voice"
	KindMedia = "media"
)

// Message is one WhatsApp message.
type Message struct {
	ID          int64
	ChatID      int64
	FromMe      bool
	Sender      string
	Time        time.Time
	Text        string
	Kind        string // KindText, KindVoice or KindMedia
	MediaPath   string // absolute path, "" if the message has no media
	MediaOnDisk bool
}

// MessageQuery selects messages from one chat. A zero Limit means 50; zero Before and After are unbounded.
type MessageQuery struct {
	Limit         int
	Before, After time.Time
}

// senderExpr resolves a message's sender in SQL: group member name, then profile push name, then
// the sender's JID. Direct chats use the chat name (see sender). ZWAMESSAGE.ZPUSHNAME is not used:
// WhatsApp stores encoded data there, not a name.
const senderExpr = `COALESCE(NULLIF(gm.ZCONTACTNAME, ''), NULLIF(pn.ZPUSHNAME, ''), gm.ZMEMBERJID, m.ZFROMJID, '')`

// messageFrom joins a message to its chat, group member, push name and media item. The push name is
// looked up by the group member's JID when there is one, because a group message's ZFROMJID is the
// group's JID.
const messageFrom = `FROM ZWAMESSAGE m
	JOIN ZWACHATSESSION c ON c.Z_PK = m.ZCHATSESSION
	LEFT JOIN ZWAGROUPMEMBER gm ON gm.Z_PK = m.ZGROUPMEMBER
	LEFT JOIN ZWAPROFILEPUSHNAME pn ON pn.ZJID = COALESCE(gm.ZMEMBERJID, m.ZFROMJID)
	LEFT JOIN ZWAMEDIAITEM mi ON mi.Z_PK = m.ZMEDIAITEM`

const messageSelect = `SELECT m.Z_PK, m.ZCHATSESSION, COALESCE(m.ZISFROMME, 0), m.ZMESSAGEDATE, COALESCE(m.ZTEXT, ''),
	COALESCE(m.ZMESSAGETYPE, 0), COALESCE(mi.ZMEDIALOCALPATH, ''), COALESCE(c.ZSESSIONTYPE, 0),
	COALESCE(c.ZPARTNERNAME, ''),
	` + senderExpr + `
	` + messageFrom

// Messages returns the newest q.Limit messages of a chat within the range, oldest first.
func (s *Store) Messages(ctx context.Context, chatID int64, q MessageQuery) ([]Message, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultMessageLimit
	}
	where := " WHERE m.ZCHATSESSION = ?"
	args := []any{chatID}
	if !q.After.IsZero() {
		where += " AND m.ZMESSAGEDATE > ?"
		args = append(args, toApple(q.After))
	}
	if !q.Before.IsZero() {
		where += " AND m.ZMESSAGEDATE < ?"
		args = append(args, toApple(q.Before))
	}
	args = append(args, limit)
	msgs, err := s.queryMessages(ctx, where+" ORDER BY m.ZMESSAGEDATE DESC, m.Z_PK DESC LIMIT ?", args...)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, nil
}

// Search returns messages whose text contains text (case-insensitive), newest first.
// chatID 0 searches every chat.
func (s *Store) Search(ctx context.Context, text string, chatID int64, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = defaultMessageLimit
	}
	where := ` WHERE m.ZTEXT LIKE ? ESCAPE '\'`
	args := []any{likePattern(text)}
	if chatID != 0 {
		where += " AND m.ZCHATSESSION = ?"
		args = append(args, chatID)
	}
	args = append(args, limit)
	return s.queryMessages(ctx, where+" ORDER BY m.ZMESSAGEDATE DESC, m.Z_PK DESC LIMIT ?", args...)
}

func (s *Store) queryMessages(ctx context.Context, tail string, args ...any) ([]Message, error) {
	rows, err := s.chat.QueryContext(ctx, messageSelect+tail, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var msgs []Message
	for rows.Next() {
		var (
			m                    Message
			fromMe, msgType      int
			sessType             int
			date                 sql.NullFloat64
			rel, chatName, other string
		)
		if err := rows.Scan(&m.ID, &m.ChatID, &fromMe, &date, &m.Text, &msgType, &rel, &sessType, &chatName, &other); err != nil {
			return nil, err
		}
		m.FromMe = fromMe != 0
		m.Time = appleTime(date)
		m.Text = Truncate(m.Text)
		m.Kind = kind(msgType)
		m.Sender = sender(m.FromMe, chatType(sessType), chatName, other)
		if rel != "" {
			m.MediaPath = filepath.Join(s.dir, "Message", filepath.FromSlash(rel))
			_, statErr := os.Stat(m.MediaPath)
			m.MediaOnDisk = statErr == nil
		}
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

func sender(fromMe bool, t ChatType, chatName, resolved string) string {
	switch {
	case fromMe:
		return "me"
	case t == TypeDirect && chatName != "":
		return chatName
	default:
		return resolved
	}
}

func kind(messageType int) string {
	switch messageType {
	case typeText, typeLink:
		return KindText
	case typeVoice:
		return KindVoice
	default:
		return KindMedia
	}
}

// Truncate caps untrusted text at 4,000 characters, marking a cut with " [truncated]".
func Truncate(text string) string {
	runes := []rune(text)
	if len(runes) <= maxTextRunes {
		return text
	}
	return string(runes[:maxTextRunes]) + truncatedSuffix
}

func draftText(raw string) string {
	var d struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(raw), &d) != nil {
		return ""
	}
	return d.Text
}
