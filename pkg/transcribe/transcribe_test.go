package transcribe

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"

	"github.com/swade1987/whatsapp-mcp/pkg/store"
)

type fixture struct {
	t       *testing.T
	dir     string
	counter string
	cfg     Config
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700)) //nolint:gosec // test script must be executable
}

// newFixture builds fake ffmpeg and whisper-cli scripts; the fake whisper appends a line to a
// counter file per invocation, writes its arguments to an args file, and prints a transcript.
func newFixture(t *testing.T, maxPerCall int) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, dir: dir, counter: filepath.Join(dir, "calls")}
	writeScript(t, filepath.Join(dir, "ffmpeg"), `for a; do out="$a"; done; echo wav > "$out"`+"\n")
	writeScript(t, filepath.Join(dir, "whisper"), fmt.Sprintf("echo x >> %q\nprintf '%%s\\n' \"$@\" > %q\nprintf '  hello world \\n\\n'\n",
		f.counter, filepath.Join(dir, "args")))
	model := filepath.Join(dir, "model.bin")
	require.NoError(t, os.WriteFile(model, []byte("m"), 0o600))
	f.cfg = Config{
		StateDir:   filepath.Join(dir, "state"),
		Model:      model,
		FFmpeg:     filepath.Join(dir, "ffmpeg"),
		Whisper:    filepath.Join(dir, "whisper"),
		MaxPerCall: maxPerCall,
	}
	return f
}

func (f *fixture) transcriber() *Transcriber {
	f.t.Helper()
	tr, err := New(f.cfg)
	require.NoError(f.t, err)
	f.t.Cleanup(func() { _ = tr.Close() })
	return tr
}

func (f *fixture) voice(id int64) store.Message {
	f.t.Helper()
	p := filepath.Join(f.dir, fmt.Sprintf("note-%d.opus", id))
	require.NoError(f.t, os.WriteFile(p, []byte("audio"), 0o600))
	return store.Message{ID: id, Kind: store.KindVoice, MediaPath: p, MediaOnDisk: true}
}

func (f *fixture) invocations() int {
	b, err := os.ReadFile(f.counter)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(f.t, err)
	return len(strings.Fields(string(b)))
}

func TestTranscribesOnceThenCaches(t *testing.T) {
	f := newFixture(t, 5)
	tr := f.transcriber()
	msgs := []store.Message{f.voice(1)}

	for range 2 {
		got := tr.Annotate(context.Background(), msgs)
		require.Equal(t, Result{Status: StatusDone, Text: "hello world"}, got[1])
	}
	require.Equal(t, 1, f.invocations())
}

// Without -mc 0, whisper prompts each window with the previous window's text, so one repeated
// phrase can loop to the end of the note (#140).
func TestWhisperGetsNoPreviousTextAsContext(t *testing.T) {
	f := newFixture(t, 5)
	f.transcriber().Annotate(context.Background(), []store.Message{f.voice(1)})
	b, err := os.ReadFile(filepath.Join(f.dir, "args"))
	require.NoError(t, err)
	require.Contains(t, "\n"+string(b), "\n-mc\n0\n")
}

func TestCacheSurvivesReopenButNotAChangedFile(t *testing.T) {
	f := newFixture(t, 5)
	m := f.voice(1)
	tr := f.transcriber()
	require.Equal(t, StatusDone, tr.Annotate(context.Background(), []store.Message{m})[1].Status)
	require.NoError(t, tr.Close())

	tr = f.transcriber()
	tr.Annotate(context.Background(), []store.Message{m})
	require.Equal(t, 1, f.invocations())

	require.NoError(t, os.WriteFile(m.MediaPath, []byte("a longer re-downloaded file"), 0o600))
	tr.Annotate(context.Background(), []store.Message{m})
	require.Equal(t, 2, f.invocations())
}

func TestNotDownloaded(t *testing.T) {
	f := newFixture(t, 5)
	tr := f.transcriber()
	m := store.Message{ID: 7, Kind: store.KindVoice, MediaPath: filepath.Join(f.dir, "gone.opus"), MediaOnDisk: false}

	got := tr.Annotate(context.Background(), []store.Message{m})
	require.Equal(t, StatusNotDownloaded, got[7].Status)
	require.Equal(t, 0, f.invocations())
}

func TestCapMarksRestPending(t *testing.T) {
	f := newFixture(t, 2)
	tr := f.transcriber()
	msgs := []store.Message{f.voice(1), f.voice(2), f.voice(3)}

	got := tr.Annotate(context.Background(), msgs)
	require.Equal(t, StatusDone, got[1].Status)
	require.Equal(t, StatusDone, got[2].Status)
	require.Equal(t, StatusPending, got[3].Status)
	require.Equal(t, 2, f.invocations())

	got = tr.Annotate(context.Background(), msgs)
	require.Equal(t, StatusDone, got[3].Status)
	require.Equal(t, 3, f.invocations())
}

func TestMissingModelIsUnavailable(t *testing.T) {
	f := newFixture(t, 5)
	f.cfg.Model = filepath.Join(f.dir, "absent.bin")
	tr := f.transcriber()

	got := tr.Annotate(context.Background(), []store.Message{f.voice(1)})
	require.Equal(t, StatusUnavailable, got[1].Status)
	require.Contains(t, got[1].Reason, "model")
	require.Equal(t, 0, f.invocations())
}

func TestMissingToolsAreUnavailable(t *testing.T) {
	f := newFixture(t, 5)
	f.cfg.FFmpeg = ""
	got := f.transcriber().Annotate(context.Background(), []store.Message{f.voice(1)})
	require.Equal(t, StatusUnavailable, got[1].Status)
	require.Contains(t, got[1].Reason, "ffmpeg")

	f = newFixture(t, 5)
	f.cfg.Whisper = filepath.Join(f.dir, "nope")
	got = f.transcriber().Annotate(context.Background(), []store.Message{f.voice(1)})
	require.Equal(t, StatusUnavailable, got[1].Status)
	require.Contains(t, got[1].Reason, "whisper")
}

func TestOneFailureDoesNotFailTheCall(t *testing.T) {
	f := newFixture(t, 5)
	failFirst := "echo x >> %[1]q\nif [ \"$(wc -l < %[1]q)\" -eq 1 ]; then echo boom >&2; exit 3; fi\necho ok\n"
	writeScript(t, f.cfg.Whisper, fmt.Sprintf(failFirst, f.counter))
	tr := f.transcriber()

	got := tr.Annotate(context.Background(), []store.Message{f.voice(1), f.voice(2)})
	require.Equal(t, StatusUnavailable, got[1].Status)
	require.Contains(t, got[1].Reason, "boom")
	require.Equal(t, Result{Status: StatusDone, Text: "ok"}, got[2])
}

func TestNonVoiceIgnored(t *testing.T) {
	f := newFixture(t, 5)
	tr := f.transcriber()
	msgs := []store.Message{
		{ID: 1, Kind: "text"},
		{ID: 2, Kind: "media", MediaPath: "/x.jpg", MediaOnDisk: true},
	}
	require.Empty(t, tr.Annotate(context.Background(), msgs))
	require.Equal(t, 0, f.invocations())
}

func TestCancelledContextStopsWork(t *testing.T) {
	f := newFixture(t, 5)
	tr := f.transcriber()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got := tr.Annotate(ctx, []store.Message{f.voice(1)})
	require.NotEqual(t, StatusDone, got[1].Status)
	require.Equal(t, 0, f.invocations())
}

func TestCacheFailureIsLoggedAndNoteStillDone(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	restore := zap.ReplaceGlobals(zap.New(core))
	t.Cleanup(restore)

	f := newFixture(t, 5)
	tr := f.transcriber()
	require.NoError(t, tr.cache.Close()) // every cache read and write now fails

	got := tr.Annotate(context.Background(), []store.Message{f.voice(1)})
	require.Equal(t, Result{Status: StatusDone, Text: "hello world"}, got[1])

	require.Equal(t, 2, logs.Len(), "one warning for the failed read, one for the failed write")
	for _, e := range logs.All() {
		require.Equal(t, zap.WarnLevel, e.Level)
		require.Equal(t, int64(1), e.ContextMap()["message_id"])
	}
}

// TestStateIsPrivate: transcripts are the user's message content, so the state directory is 0700
// (tightened if it already exists) and the cache file 0600, whatever the umask.
func TestStateIsPrivate(t *testing.T) {
	f := newFixture(t, 5)
	require.NoError(t, os.MkdirAll(f.cfg.StateDir, 0o755))
	require.NoError(t, os.Chmod(f.cfg.StateDir, 0o755))
	f.transcriber()

	dir, err := os.Stat(f.cfg.StateDir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dir.Mode().Perm())
	cache, err := os.Stat(filepath.Join(f.cfg.StateDir, "transcripts.sqlite"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), cache.Mode().Perm())
}

// TestCacheWaitsWhenBusy: two servers can share the cache, so a write waits for the other's lock
// instead of failing at once with SQLITE_BUSY.
func TestCacheWaitsWhenBusy(t *testing.T) {
	tr := newFixture(t, 5).transcriber()
	var ms int
	require.NoError(t, tr.cache.QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&ms))
	require.Equal(t, 5000, ms)
}
