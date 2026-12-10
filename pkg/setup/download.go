package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

const (
	// ModelURL is where the Whisper model is fetched from: whisper.cpp's large-v3-turbo build on Hugging Face,
	// pinned to a repository commit so a later upload to the repository does not change the file it serves.
	ModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-large-v3-turbo.bin"
	// ModelSHA256 is the SHA-256 of the file at ModelURL, as published in its Git LFS pointer
	// at that commit (https://huggingface.co/ggerganov/whisper.cpp/raw/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-large-v3-turbo.bin).
	ModelSHA256 = "1fc70f774d38eb169993ac391eea357ef47c88757ef72ee5943879b7e8e2bc69"
	// ModelSize is the size in bytes of the file at ModelURL, from the same LFS pointer.
	ModelSize int64 = 1624555275
)

// Getter streams the body found at url into w. EnsureModel takes one so tests can stand in for the network.
type Getter = func(ctx context.Context, url string, w io.Writer) error

// downloadClient has no overall timeout: the model is about 1.6 GB, and a slow but healthy download
// must be allowed to finish. The caller's context bounds the whole transfer; these timeouts only stop
// a server that never answers from hanging the connection or the response headers.
var downloadClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   30 * time.Second,
	ResponseHeaderTimeout: time.Minute,
	ForceAttemptHTTP2:     true,
}}

// HTTPGet is the Getter that downloads over HTTP(S), following redirects. The request is bound to ctx,
// and any non-2xx status is an error, so an error page is never written to w. There is no idle-read
// timeout: a server that stops sending mid-body stalls the download until ctx is canceled (Ctrl-C).
// Errors name url.
func HTTPGet(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	return nil
}

// GetModel downloads url over HTTP(S) and fails unless the bytes match ModelSHA256. It is the Getter
// to pass to EnsureModel, so the download is always verified.
func GetModel(ctx context.Context, url string, w io.Writer) error {
	return VerifySHA256(HTTPGet, ModelSHA256)(ctx, url, w)
}

// VerifySHA256 wraps get so the bytes it writes are hashed on the way through, and returns an error if
// their SHA-256 is not want (lowercase hex). Paired with EnsureModel, a mismatched download is removed
// rather than moved into place.
func VerifySHA256(get Getter, want string) Getter {
	return func(ctx context.Context, url string, w io.Writer) error {
		h := sha256.New()
		if err := get(ctx, url, io.MultiWriter(w, h)); err != nil {
			return err
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", url, got, want)
		}
		return nil
	}
}
