package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/swade1987/whatsapp-mcp/pkg/store/storetest"
)

func collect(t *testing.T, s *Store) map[int64]Record {
	t.Helper()
	recs := map[int64]Record{}
	var ids []int64
	err := s.EachMessage(context.Background(), func(r Record) error {
		recs[r.ID] = r
		ids = append(ids, r.ID)
		return nil
	})
	require.NoError(t, err)
	require.IsIncreasing(t, ids)
	return recs
}

func TestEachMessageReturnsEveryMessage(t *testing.T) {
	recs := collect(t, open(t))
	require.Len(t, recs, storetest.MessageCount)
	require.Contains(t, recs, storetest.MsgStatus)
}

func TestEachMessageKeepsFullText(t *testing.T) {
	r := collect(t, open(t))[storetest.MsgLong]
	require.Len(t, r.Text, 5000)
	require.NotContains(t, r.Text, "[truncated]")
}

func TestEachMessageFields(t *testing.T) {
	dir := storetest.Build(t)
	s, err := Open(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	recs := collect(t, s)

	v := recs[storetest.MsgVoice]
	require.Equal(t, KindVoice, v.Kind)
	require.Equal(t, 3, v.MessageType)
	require.Equal(t, filepath.Join(dir, "Message", storetest.VoiceFile), v.MediaPath)
	require.Equal(t, storetest.VoiceTitle, v.MediaTitle)
	require.Equal(t, storetest.VoiceSize, v.MediaSize)
	require.Equal(t, storetest.StanzaPrefix+"12", v.StanzaID)
	require.Equal(t, storetest.ChatDirect, v.ChatID)

	m := recs[storetest.MsgFromMe]
	require.True(t, m.FromMe)
	require.Equal(t, "me", m.Sender)
	require.Empty(t, m.SenderJID)

	require.Equal(t, "Erin", recs[storetest.MsgGroupNamed].Sender)
	require.Equal(t, "Grace", recs[storetest.MsgGroupMemberPush].Sender)
	require.Equal(t, "Bob", recs[storetest.MsgGroupContact].Sender)
	// A group message's ZFROMJID is the group; SenderJID is the member who sent it.
	require.Equal(t, "447700900010@s.whatsapp.net", recs[storetest.MsgGroupNamed].SenderJID)
	require.Equal(t, "447700900001@s.whatsapp.net", recs[storetest.MsgEpoch].SenderJID)
	require.Equal(t, time.Unix(978307200, 0).UTC(), recs[storetest.MsgEpoch].Time)

	gone := recs[storetest.MsgMissing]
	require.Empty(t, gone.MediaTitle)
	require.Zero(t, gone.MediaSize)
	plain := recs[storetest.MsgLink]
	require.Empty(t, plain.MediaPath)
	require.Equal(t, KindText, plain.Kind)
}

func TestEachMessageStopsOnCallbackError(t *testing.T) {
	sentinel := errors.New("stop")
	calls := 0
	err := open(t).EachMessage(context.Background(), func(Record) error {
		calls++
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)
	require.Equal(t, 1, calls)
}

func TestAllChatsIncludesHiddenSessions(t *testing.T) {
	chats, err := open(t).AllChats(context.Background())
	require.NoError(t, err)
	require.Len(t, chats, 14)
	for i, c := range chats {
		require.Equal(t, int64(i+1), c.ID)
	}
	require.Equal(t, TypeStatus, chats[storetest.ChatStatus-1].Type)
}
