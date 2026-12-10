package store

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLiveCounts(t *testing.T) {
	if os.Getenv("WAMCP_LIVE") != "1" {
		t.Skip("set WAMCP_LIVE=1 to read the real WhatsApp databases")
	}
	s, err := Open(DefaultContainerDir())
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	chats, err := s.ListChats(context.Background(), ChatFilter{Limit: 1000, IncludeArchived: true})
	require.NoError(t, err)
	require.NotEmpty(t, chats)

	for _, c := range chats {
		got, err := s.Chat(context.Background(), c.ID)
		require.NoError(t, err)
		require.Equal(t, c.Name, got.Name)
	}
}
