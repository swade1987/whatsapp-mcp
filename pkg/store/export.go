package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"time"
)

// Record is one message with everything the backup keeps. Text is never truncated.
type Record struct {
	ID, ChatID  int64
	FromMe      bool
	SenderJID   string    // group member's JID in a group, else ZFROMJID; "" if neither is set
	Sender      string    // same resolution as Message.Sender ("me" when FromMe)
	Time        time.Time // zero if ZMESSAGEDATE is NULL
	MessageType int       // raw ZMESSAGETYPE
	Kind        string    // KindText, KindVoice or KindMedia
	Text        string    // full ZTEXT, "" if NULL
	StanzaID    string
	MediaPath   string // absolute (container/Message/<ZMEDIALOCALPATH>), "" if none
	MediaTitle  string // ZWAMEDIAITEM.ZTITLE, "" if NULL
	MediaSize   int64  // ZWAMEDIAITEM.ZFILESIZE, 0 if NULL
}

const exportSelect = `SELECT m.Z_PK, m.ZCHATSESSION, COALESCE(m.ZISFROMME, 0), COALESCE(gm.ZMEMBERJID, m.ZFROMJID, ''), m.ZMESSAGEDATE,
	COALESCE(m.ZMESSAGETYPE, 0), COALESCE(m.ZTEXT, ''), COALESCE(m.ZSTANZAID, ''),
	COALESCE(mi.ZMEDIALOCALPATH, ''), COALESCE(mi.ZTITLE, ''), COALESCE(mi.ZFILESIZE, 0),
	COALESCE(c.ZSESSIONTYPE, 0), COALESCE(c.ZPARTNERNAME, ''),
	` + senderCols + `
	` + messageFrom + ` ORDER BY m.Z_PK`

// EachMessage streams every message, in every session including status and broadcast, to fn in
// Z_PK order with full text. It stops at, and returns, the first error from fn.
func (s *Store) EachMessage(ctx context.Context, fn func(Record) error) error {
	rows, err := s.chat.QueryContext(ctx, exportSelect)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	names := s.newSenderNamer()
	for rows.Next() {
		r, err := s.scanRecord(ctx, rows, names)
		if err != nil {
			return err
		}
		if err := fn(r); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) scanRecord(ctx context.Context, rows *sql.Rows, names *senderNamer) (Record, error) {
	var (
		r                Record
		fromMe, sessType int
		date             sql.NullFloat64
		rel, chatName    string
		parts            senderParts
	)
	dest := append([]any{&r.ID, &r.ChatID, &fromMe, &r.SenderJID, &date, &r.MessageType, &r.Text, &r.StanzaID,
		&rel, &r.MediaTitle, &r.MediaSize, &sessType, &chatName}, parts.dest()...)
	if err := rows.Scan(dest...); err != nil {
		return Record{}, err
	}
	r.FromMe = fromMe != 0
	r.Time = appleTime(date)
	r.Kind = kind(r.MessageType)
	var err error
	if r.Sender, err = names.sender(ctx, r.FromMe, chatType(sessType), chatName, parts); err != nil {
		return Record{}, err
	}
	if rel != "" {
		r.MediaPath = filepath.Join(s.dir, "Message", filepath.FromSlash(rel))
	}
	return r, nil
}

// AllChats returns every chat session, including status and broadcast ones, in Z_PK order.
func (s *Store) AllChats(ctx context.Context) ([]Chat, error) {
	return s.queryChats(ctx, "", "ORDER BY Z_PK")
}
