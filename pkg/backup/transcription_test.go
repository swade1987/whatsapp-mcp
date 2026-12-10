package backup

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTranscriptionOff(t *testing.T) {
	dir := t.TempDir()
	require.False(t, TranscriptionOff(dir))
	require.NoError(t, os.WriteFile(NoTranscriptionPath(dir), nil, 0o600))
	require.True(t, TranscriptionOff(dir))
}
