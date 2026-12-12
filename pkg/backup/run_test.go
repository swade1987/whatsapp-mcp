package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swade1987/whatsapp-mcp/pkg/store"
	"github.com/swade1987/whatsapp-mcp/pkg/store/storetest"
	"github.com/swade1987/whatsapp-mcp/pkg/transcribe"
)

const (
	sentinel   = "2000-01-01T00:00:00Z"
	helloVoice = "hello voice"
	anyPath    = "/x"
)

// runOnce opens the fixture read-only, runs one backup with tr, and closes the store.
func runOnce(t *testing.T, b *Backup, dir string, tr Transcriber) Report {
	t.Helper()
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	rep, err := b.Run(context.Background(), s, tr, "test")
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// mutate runs q against the fixture's ChatStorage.sqlite, read-write, then closes it.
func mutate(t *testing.T, dir, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "ChatStorage.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
}

func (b *Backup) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := b.row(t, q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (b *Backup) str(t *testing.T, q string, args ...any) sql.NullString {
	t.Helper()
	var s sql.NullString
	if err := b.row(t, q, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// snapshot renders every row of tbl, every column, so two snapshots differ if anything changed.
func (b *Backup) snapshot(t *testing.T, tbl string) string {
	t.Helper()
	rows, err := b.DB().QueryContext(context.Background(), `SELECT * FROM `+tbl+` ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sb, "%v\n", vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func TestRunCopiesEverything(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	rep := runOnce(t, b, dir, nil)
	if rep.MessagesInSource != storetest.MessageCount || rep.MessagesAdded != storetest.MessageCount || rep.ChatsInSource != 14 {
		t.Errorf("report = %+v", rep)
	}
	if rep.RunID == 0 {
		t.Error("RunID is 0")
	}
	if n := b.count(t, `SELECT count(*) FROM messages WHERE gone_from_source_at IS NULL`); n != storetest.MessageCount {
		t.Errorf("present messages = %d", n)
	}
	if n := b.count(t, `SELECT count(*) FROM chats WHERE gone_from_source_at IS NULL`); n != 14 {
		t.Errorf("present chats = %d", n)
	}
	if n := b.count(t, `SELECT length(text) FROM messages WHERE message_id = ?`, storetest.MsgLong); n != 5000 {
		t.Errorf("long text length = %d", n)
	}
	var mt, mp string
	if err := b.row(t, `SELECT media_type, media_path FROM messages WHERE message_id = ?`, storetest.MsgVoice).Scan(&mt, &mp); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "Message", filepath.FromSlash(storetest.VoiceFile))
	if mt != "voice" || mp != want || !filepath.IsAbs(mp) {
		t.Errorf("voice media = %q %q, want voice %q", mt, mp, want)
	}
	if s := b.str(t, `SELECT sender_name FROM messages WHERE message_id = ?`, storetest.MsgFromMe); s.String != "me" {
		t.Errorf("from-me sender = %q", s.String)
	}
	checkOneOKRun(t, b)
}

func checkOneOKRun(t *testing.T, b *Backup) {
	t.Helper()
	var status, version string
	if err := b.row(t, `SELECT status, version FROM backup_runs`).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if n := b.count(t, `SELECT count(*) FROM backup_runs`); n != 1 || status != "ok" || version != "test" {
		t.Errorf("runs = %d, status %q, version %q", n, status, version)
	}
	if n := b.count(t, `SELECT count(*) FROM backup_runs WHERE finished_at IS NOT NULL AND messages_added = ?
		AND messages_in_source = ? AND chats_in_source = 14`, storetest.MessageCount, storetest.MessageCount); n != 1 {
		t.Error("run row counts or finished_at not recorded")
	}
}

func TestSecondRunChangesNothing(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	// A sentinel makes any rewrite visible even within the same second.
	if _, err := b.exec(`UPDATE messages SET updated_at = ?`, sentinel); err != nil {
		t.Fatal(err)
	}
	if _, err := b.exec(`UPDATE chats SET updated_at = ?`, sentinel); err != nil {
		t.Fatal(err)
	}
	rep := runOnce(t, b, dir, nil)
	if rep.MessagesAdded != 0 || rep.MessagesUpdated != 0 || rep.MessagesGone != 0 {
		t.Errorf("second report = %+v", rep)
	}
	if n := b.count(t, `SELECT count(*) FROM messages`); n != storetest.MessageCount {
		t.Errorf("messages = %d", n)
	}
	if n := b.count(t, `SELECT count(*) FROM messages WHERE updated_at <> ?`, sentinel); n != 0 {
		t.Errorf("%d messages rewritten", n)
	}
	if n := b.count(t, `SELECT count(*) FROM chats WHERE updated_at <> ?`, sentinel); n != 0 {
		t.Errorf("%d chats rewritten", n)
	}
}

func TestMessageGoneFromSourceIsKept(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	mutate(t, dir, `DELETE FROM ZWAMESSAGE WHERE Z_PK = ?`, storetest.MsgGroupPush)
	rep := runOnce(t, b, dir, nil)
	if rep.MessagesGone != 1 || rep.MessagesInSource != storetest.MessageCount-1 {
		t.Errorf("report = %+v", rep)
	}
	var text string
	var gone sql.NullString
	if err := b.row(t, `SELECT text, gone_from_source_at FROM messages WHERE message_id = ?`, storetest.MsgGroupPush).
		Scan(&text, &gone); err != nil {
		t.Fatal(err)
	}
	if text != "From Frank" || !gone.Valid {
		t.Errorf("gone row = %q, gone %v", text, gone)
	}
	if n := b.count(t, `SELECT count(*) FROM messages WHERE gone_from_source_at IS NOT NULL`); n != 1 {
		t.Errorf("%d rows marked gone", n)
	}
	if _, err := b.exec(`UPDATE messages SET gone_from_source_at = ? WHERE message_id = ?`, sentinel, storetest.MsgGroupPush); err != nil {
		t.Fatal(err)
	}
	rep = runOnce(t, b, dir, nil)
	if rep.MessagesGone != 0 {
		t.Errorf("third report = %+v", rep)
	}
	if g := b.str(t, `SELECT gone_from_source_at FROM messages WHERE message_id = ?`, storetest.MsgGroupPush); g.String != sentinel {
		t.Errorf("gone_from_source_at changed to %v", g)
	}
}

func TestBlankedTextIsKept(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	mutate(t, dir, `UPDATE ZWAMESSAGE SET ZTEXT = NULL, ZMESSAGETYPE = 14 WHERE Z_PK = ?`, storetest.MsgGroupNamed)
	rep := runOnce(t, b, dir, nil)
	if rep.MessagesUpdated != 1 {
		t.Errorf("report = %+v", rep)
	}
	var text string
	var typ int
	if err := b.row(t, `SELECT text, message_type FROM messages WHERE message_id = ?`, storetest.MsgGroupNamed).
		Scan(&text, &typ); err != nil {
		t.Fatal(err)
	}
	if text != "Group hello" || typ != 14 {
		t.Errorf("row = %q type %d", text, typ)
	}
	if n := b.count(t, `SELECT count(*) FROM message_text_history`); n != 0 {
		t.Errorf("history rows = %d", n)
	}
}

func TestEditedTextGoesToHistory(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	mutate(t, dir, `UPDATE ZWAMESSAGE SET ZTEXT = 'edited' WHERE Z_PK = ?`, storetest.MsgFromMe)
	rep := runOnce(t, b, dir, nil)
	if rep.MessagesUpdated != 1 || rep.MessagesAdded != 0 {
		t.Errorf("report = %+v", rep)
	}
	if s := b.str(t, `SELECT text FROM messages WHERE message_id = ?`, storetest.MsgFromMe); s.String != "edited" {
		t.Errorf("text = %q", s.String)
	}
	if s := b.str(t, `SELECT text FROM message_text_history WHERE message_id = ?`, storetest.MsgFromMe); s.String != "My reply" {
		t.Errorf("history = %q", s.String)
	}
}

func TestNullDateStoredAsNull(t *testing.T) {
	dir := storetest.Build(t)
	mutate(t, dir, `UPDATE ZWAMESSAGE SET ZMESSAGEDATE = NULL WHERE Z_PK = ?`, storetest.MsgLink)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	if s := b.str(t, `SELECT sent_at FROM messages WHERE message_id = ?`, storetest.MsgLink); s.Valid {
		t.Errorf("sent_at = %q, want NULL", s.String)
	}
	// MsgEpoch's date is 0, a real time (2001-01-01), not unknown.
	if s := b.str(t, `SELECT sent_at FROM messages WHERE message_id = ?`, storetest.MsgEpoch); s.String != "2001-01-01T00:00:00Z" {
		t.Errorf("epoch sent_at = %v", s)
	}
}

type fakeTranscriber struct {
	text  string
	asked []int64
}

func (f *fakeTranscriber) Annotate(_ context.Context, msgs []store.Message) map[int64]transcribe.Result {
	out := map[int64]transcribe.Result{}
	for _, m := range msgs {
		f.asked = append(f.asked, m.ID)
		if m.ID == storetest.MsgVoice && m.Kind == store.KindVoice && m.MediaOnDisk {
			out[m.ID] = transcribe.Result{Status: transcribe.StatusDone, Text: f.text}
		} else {
			out[m.ID] = transcribe.Result{Status: transcribe.StatusUnavailable, Reason: "fake"}
		}
	}
	return out
}

func TestTranscriptsFilledOnceAndKept(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	first := &fakeTranscriber{text: helloVoice}
	rep := runOnce(t, b, dir, first)
	if rep.TranscriptsAdded != 1 {
		t.Errorf("first report = %+v", rep)
	}
	if fmt.Sprint(first.asked) != fmt.Sprint([]int64{storetest.MsgVoice}) {
		t.Errorf("first asked = %v", first.asked)
	}
	var tr string
	var at sql.NullString
	if err := b.row(t, `SELECT transcript, transcribed_at FROM messages WHERE message_id = ?`, storetest.MsgVoice).Scan(&tr, &at); err != nil {
		t.Fatal(err)
	}
	if tr != helloVoice || !at.Valid {
		t.Errorf("transcript = %q at %v", tr, at)
	}
	second := &fakeTranscriber{text: "different"}
	rep = runOnce(t, b, dir, second)
	if rep.TranscriptsAdded != 0 {
		t.Errorf("second report = %+v", rep)
	}
	for _, id := range second.asked {
		if id == storetest.MsgVoice {
			t.Error("asked about MsgVoice again")
		}
	}
	if s := b.str(t, `SELECT transcript FROM messages WHERE message_id = ?`, storetest.MsgVoice); s.String != helloVoice {
		t.Errorf("transcript = %q", s.String)
	}
	if n := b.count(t, `SELECT transcripts_added FROM backup_runs ORDER BY run_id LIMIT 1`); n != 1 {
		t.Errorf("first run transcripts_added = %d", n)
	}
}

var errSourceRead = errors.New("source read failed")

// failingSource yields the real store's first two records with changed text, then fails.
type failingSource struct{ *store.Store }

func (f failingSource) EachMessage(ctx context.Context, fn func(store.Record) error) error {
	n := 0
	return f.Store.EachMessage(ctx, func(r store.Record) error {
		if n == 2 {
			return errSourceRead
		}
		n++
		r.Text = "CHANGED"
		return fn(r)
	})
}

func TestFailedReadRollsBack(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	before := b.snapshot(t, "messages") + b.snapshot(t, "chats") + b.snapshot(t, "message_text_history")

	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	_, err = b.Run(context.Background(), failingSource{s}, nil, "test")
	if !errors.Is(err, errSourceRead) {
		t.Fatalf("Run err = %v", err)
	}
	after := b.snapshot(t, "messages") + b.snapshot(t, "chats") + b.snapshot(t, "message_text_history")
	if before != after {
		t.Errorf("rows changed by a failed run:\nbefore %s\nafter %s", before, after)
	}
	if n := b.count(t, `SELECT count(*) FROM messages WHERE gone_from_source_at IS NOT NULL`); n != 0 {
		t.Errorf("%d rows marked gone", n)
	}
	var status string
	var msg, finished sql.NullString
	if err := b.row(t, `SELECT status, error, finished_at FROM backup_runs ORDER BY run_id DESC LIMIT 1`).
		Scan(&status, &msg, &finished); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(msg.String, errSourceRead.Error()) || !finished.Valid {
		t.Errorf("latest run = %q %v %v", status, msg, finished)
	}
}

func TestRecordFailure(t *testing.T) {
	b := openTemp(t)
	if err := b.RecordFailure("v", errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	var status, version, msg string
	var finished sql.NullString
	if err := b.row(t, `SELECT status, version, error, finished_at FROM backup_runs`).Scan(&status, &version, &msg, &finished); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || version != "v" || msg != "boom" || !finished.Valid {
		t.Errorf("row = %q %q %q %v", status, version, msg, finished)
	}
}

func TestMediaType(t *testing.T) {
	cases := []struct {
		typ  int
		path string
		want string
	}{
		{1, anyPath, "image"},
		{2, anyPath, "video"},
		{3, anyPath, "voice"},
		{8, anyPath, "document"},
		{11, anyPath, "gif"},
		{15, anyPath, "sticker"},
		{0, anyPath, "link_preview"},
		{7, anyPath, "link_preview"},
		{99, anyPath, "other"},
		{1, "", ""},
		{3, "", ""},
	}
	for _, c := range cases {
		if got := MediaType(c.typ, c.path); got != c.want {
			t.Errorf("MediaType(%d, %q) = %q, want %q", c.typ, c.path, got, c.want)
		}
	}
}

func TestNulledDateIsKept(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	runOnce(t, b, dir, nil)
	stored := b.str(t, `SELECT sent_at FROM messages WHERE message_id = ?`, storetest.MsgLink)
	if !stored.Valid {
		t.Fatal("first run stored no sent_at")
	}
	mutate(t, dir, `UPDATE ZWAMESSAGE SET ZMESSAGEDATE = NULL WHERE Z_PK = ?`, storetest.MsgLink)
	runOnce(t, b, dir, nil)
	if s := b.str(t, `SELECT sent_at FROM messages WHERE message_id = ?`, storetest.MsgLink); s != stored {
		t.Errorf("sent_at = %v, want %v", s, stored)
	}
}

// cancellingTranscriber cancels the run's context mid-transcription, as a SIGTERM would.
type cancellingTranscriber struct{ cancel context.CancelFunc }

func (c cancellingTranscriber) Annotate(_ context.Context, _ []store.Message) map[int64]transcribe.Result {
	c.cancel()
	return nil
}

func TestCancelDuringTranscriptionStillRecordsOK(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rep, err := b.Run(ctx, s, cancellingTranscriber{cancel: cancel}, "test")
	if err != nil {
		t.Fatalf("Run err = %v", err)
	}
	var status string
	var finished sql.NullString
	var added int
	if err := b.row(t, `SELECT status, finished_at, messages_added FROM backup_runs WHERE run_id = ?`, rep.RunID).
		Scan(&status, &finished, &added); err != nil {
		t.Fatal(err)
	}
	if status != "ok" || !finished.Valid || added != rep.MessagesAdded || added == 0 {
		t.Errorf("run = %q %v added %d, report %+v", status, finished, added, rep)
	}
}

// A connection whose ROLLBACK failed is discarded, so the pool never hands out one still inside a transaction.
func TestDiscardedConnLeavesNoOpenTransaction(t *testing.T) {
	b := openTemp(t)
	ctx := context.Background()
	conn, err := b.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	discard(conn)
	_ = conn.Close()
	if _, err := b.db.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatalf("next transaction: %v", err)
	}
	if _, err := b.db.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
}

// A run that was killed (a second Ctrl-C, a crash) never finishes its backup_runs row. The next run
// closes it as failed, so `running` only ever means a run in progress.
func TestRunMarksAbandonedRunsInterrupted(t *testing.T) {
	dir := storetest.Build(t)
	b := openTemp(t)
	if _, err := b.exec(`INSERT INTO backup_runs (started_at, finished_at, status, error, version) VALUES
		('2026-01-01T00:00:00Z', NULL, 'running', NULL, 'old'),
		('2026-01-01T01:00:00Z', '2026-01-01T01:01:00Z', 'ok', NULL, 'kept-ok'),
		('2026-01-01T02:00:00Z', '2026-01-01T02:01:00Z', 'failed', 'boom', 'kept-failed')`); err != nil {
		t.Fatal(err)
	}
	finishedRuns := b.snapshot(t, "backup_runs WHERE status <> 'running'")
	if n := strings.Count(finishedRuns, "\n"); n != 2 {
		t.Fatalf("seeded %d finished runs, want 2", n)
	}
	rep := runOnce(t, b, dir, nil)

	if got := b.snapshot(t, "backup_runs WHERE version LIKE 'kept-%'"); got != finishedRuns {
		t.Errorf("finished runs changed:\n%s\nwant:\n%s", got, finishedRuns)
	}

	var status string
	var msg, finished sql.NullString
	if err := b.row(t, `SELECT status, error, finished_at FROM backup_runs WHERE version = 'old'`).Scan(&status, &msg, &finished); err != nil {
		t.Fatal(err)
	}
	if status != runFailed || msg.String != "interrupted" || !finished.Valid {
		t.Errorf("abandoned run = %q %v %v, want failed, interrupted, a finish time", status, msg, finished)
	}
	if err := b.row(t, `SELECT status, error FROM backup_runs WHERE run_id = ?`, rep.RunID).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if status != runOK || msg.Valid {
		t.Errorf("this run = %q %v, want ok and no error", status, msg)
	}
}

// overlappingTranscriber starts a second backup of the same file while the first is transcribing.
// The backup command's lock (see Lock) stops that happening, but Run does not take the lock itself.
type overlappingTranscriber struct {
	t         *testing.T
	path, src string
}

func (o overlappingTranscriber) Annotate(_ context.Context, _ []store.Message) map[int64]transcribe.Result {
	second, err := Open(o.path)
	if err != nil {
		o.t.Fatal(err)
	}
	defer func() { _ = second.Close() }()
	runOnce(o.t, second, o.src, nil)
	return nil
}

// The second run closes the first one's row as interrupted, but the first then finishes: its row
// must end up ok with no error left over.
func TestOverlappingRunStillFinishesOK(t *testing.T) {
	dir := storetest.Build(t)
	path := filepath.Join(t.TempDir(), "backup.sqlite")
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	rep := runOnce(t, b, dir, overlappingTranscriber{t: t, path: path, src: dir})

	var status string
	var msg sql.NullString
	if err := b.row(t, `SELECT status, error FROM backup_runs WHERE run_id = ?`, rep.RunID).Scan(&status, &msg); err != nil {
		t.Fatal(err)
	}
	if status != runOK || msg.Valid {
		t.Errorf("first run = %q %v, want ok and no error", status, msg)
	}
	if n := b.count(t, `SELECT count(*) FROM backup_runs WHERE status = 'ok'`); n != 2 {
		t.Errorf("ok runs = %d, want 2", n)
	}
}

// backup_runs.status values.
const (
	runOK     = "ok"
	runFailed = "failed"
)
