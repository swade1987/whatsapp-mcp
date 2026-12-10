package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const (
	phoneJIDSuffix = "@s.whatsapp.net"
	lidJIDSuffix   = "@lid"
)

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// likePattern builds a case-insensitive "contains" pattern for LIKE ... ESCAPE '\'.
func likePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// PhoneNumber returns the digits-only phone number for a one-to-one chat, or ErrNoPhone.
func (s *Store) PhoneNumber(ctx context.Context, chatID int64) (string, error) {
	c, err := s.Chat(ctx, chatID)
	if err != nil {
		return "", err
	}
	switch {
	case strings.HasSuffix(c.JID, phoneJIDSuffix):
		if d := onlyDigits(strings.TrimSuffix(c.JID, phoneJIDSuffix)); d != "" {
			return d, nil
		}
	case strings.HasSuffix(c.JID, lidJIDSuffix):
		for _, col := range []string{"ZLID", "ZWHATSAPPID"} {
			var phone sql.NullString
			err := s.contacts.QueryRowContext(ctx,
				`SELECT ZPHONENUMBER FROM ZWAADDRESSBOOKCONTACT WHERE `+col+` = ? AND ZPHONENUMBER IS NOT NULL LIMIT 1`,
				c.JID).Scan(&phone)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return "", err
			}
			if d := onlyDigits(phone.String); d != "" {
				return d, nil
			}
		}
	}
	return "", ErrNoPhone
}

// SavedDraft returns the unsent draft WhatsApp saved for a chat, or "" if none. A non-empty
// ZSAVEDINPUT with no extractable text yields ErrUnreadableDraft, never an empty draft.
func (s *Store) SavedDraft(ctx context.Context, chatID int64) (string, error) {
	var raw sql.NullString
	err := s.chat.QueryRowContext(ctx, `SELECT ZSAVEDINPUT FROM ZWACHATSESSION WHERE Z_PK = ?`, chatID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil || !raw.Valid || raw.String == "" {
		return "", err
	}
	text := draftText(raw.String)
	if text == "" {
		return "", ErrUnreadableDraft
	}
	return text, nil
}
