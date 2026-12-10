package transcribe

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/swade1987/whatsapp-mcp/pkg/store"
)

func TestLiveTranscribe(t *testing.T) {
	if os.Getenv("WAMCP_LIVE") != "1" {
		t.Skip("set WAMCP_LIVE=1 to transcribe a real voice note")
	}
	s, err := store.Open(store.DefaultContainerDir())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	ctx := context.Background()
	chats, err := s.ListChats(ctx, store.ChatFilter{Limit: 1000, IncludeArchived: true})
	require.NoError(t, err)
	var note *store.Message
	for _, c := range chats {
		msgs, err := s.Messages(ctx, c.ID, store.MessageQuery{Limit: 200})
		require.NoError(t, err)
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Kind == store.KindVoice && msgs[i].MediaOnDisk {
				note = &msgs[i]
				break
			}
		}
		if note != nil {
			break
		}
	}
	require.NotNil(t, note, "no voice note with audio on disk")

	cfg := DefaultConfig()
	cfg.StateDir = t.TempDir() // keep the test's cache out of the real state directory
	tr, err := New(cfg)
	require.NoError(t, err)
	defer func() { _ = tr.Close() }()

	start := time.Now()
	res := tr.Annotate(ctx, []store.Message{*note})[note.ID]
	t.Logf("status=%s elapsed=%s text=%q reason=%q", res.Status, time.Since(start), res.Text, res.Reason)
	require.Equal(t, StatusDone, res.Status, res.Reason)
	require.NotEmpty(t, res.Text)
}
