package setup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHTTPGetWritesBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("weights"))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	require.NoError(t, HTTPGet(context.Background(), srv.URL, &buf))
	require.Equal(t, "weights", buf.String())
}

func TestHTTPGetRejectsNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	err := HTTPGet(context.Background(), srv.URL, &buf)
	require.ErrorContains(t, err, "404")
	require.Zero(t, buf.Len(), "an error page must not be written as the model")
}

func TestHTTPGetStopsWhenContextCancelled(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("first chunk"))
		w.(http.Flusher).Flush()
		<-release
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, HTTPGet(ctx, srv.URL, &bytes.Buffer{}), context.DeadlineExceeded)
}

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestVerifySHA256AcceptsMatch(t *testing.T) {
	calls := 0
	var buf bytes.Buffer
	get := VerifySHA256(fakeGet(&calls, "weights", nil), sum("weights"))
	require.NoError(t, get(context.Background(), "u", &buf))
	require.Equal(t, "weights", buf.String())
}

func TestVerifySHA256RejectsMismatch(t *testing.T) {
	calls := 0
	get := VerifySHA256(fakeGet(&calls, "tampered", nil), sum("weights"))
	require.ErrorContains(t, get(context.Background(), "u", &bytes.Buffer{}), "SHA-256 mismatch")
}

func TestEnsureModelDiscardsDownloadWithWrongChecksum(t *testing.T) {
	state := t.TempDir()
	calls := 0
	get := VerifySHA256(fakeGet(&calls, "tampered", nil), sum("weights"))
	path, downloaded, err := EnsureModel(context.Background(), state, "u", get)
	require.Error(t, err)
	require.False(t, downloaded)
	require.Empty(t, path)
	model := filepath.Join(state, "models", "ggml-large-v3-turbo.bin")
	require.NoFileExists(t, model)
	require.NoFileExists(t, model+".part")
}

func TestGetModelVerifiesChecksum(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not the model"))
	}))
	defer srv.Close()

	require.ErrorContains(t, GetModel(context.Background(), srv.URL, &bytes.Buffer{}), "SHA-256 mismatch")
}

func TestDownloadErrorNamesURLOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer srv.Close()

	_, _, err := EnsureModel(context.Background(), t.TempDir(), srv.URL, HTTPGet)
	require.Error(t, err)
	require.Equal(t, 1, strings.Count(err.Error(), srv.URL), err.Error())
}
