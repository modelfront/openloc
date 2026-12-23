package httputil

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	kzstd "github.com/klauspost/compress/zstd"
)

func compressed(t *testing.T, h http.Handler) http.Handler {
	t.Helper()
	return Compress()(h)
}

func serveBody(contentType, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	})
}

func get(h http.Handler, acceptEncoding string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, enc string, body []byte) string {
	t.Helper()
	var r io.Reader
	switch enc {
	case "gzip":
		gr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r = gr
	case "zstd":
		zr, err := kzstd.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		r = zr
	default:
		return string(body)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

var bigJSON = `{"data":[` + strings.Repeat(`{"id":1,"status":"approved"},`, 200) + `{}]}`

func TestCompress_NegotiatesTheEncoding(t *testing.T) {
	h := compressed(t, serveBody("application/json", bigJSON))
	for _, tc := range []struct{ accept, want string }{
		{"gzip, deflate, br, zstd", "zstd"},
		{"gzip", "gzip"},
		{"", ""},
		{"br", ""},
	} {
		rec := get(h, tc.accept)
		if got := rec.Header().Get("Content-Encoding"); got != tc.want {
			t.Errorf("Accept-Encoding %q: Content-Encoding = %q, want %q", tc.accept, got, tc.want)
			continue
		}
		if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
			t.Errorf("Accept-Encoding %q: Vary = %q, want Accept-Encoding", tc.accept, rec.Header().Get("Vary"))
		}
		if got := decode(t, tc.want, rec.Body.Bytes()); got != bigJSON {
			t.Errorf("Accept-Encoding %q: body does not round-trip", tc.accept)
		}
		if tc.want != "" && rec.Body.Len() >= len(bigJSON)/4 {
			t.Errorf("Accept-Encoding %q: %d bytes from %d, want real compression", tc.accept, rec.Body.Len(), len(bigJSON))
		}
	}
}

// The editor fetches the word segmenter's WebAssembly module, which is mostly
// dictionary text, so it is compressed like a script.
func TestCompress_CompressesWebAssembly(t *testing.T) {
	body := "\x00asm\x01\x00\x00\x00" + strings.Repeat("ウィンドウ窓口หน้าต่าง", 400)
	rec := get(compressed(t, serveBody("application/wasm", body)), "gzip, zstd")
	if enc := rec.Header().Get("Content-Encoding"); enc != "zstd" {
		t.Fatalf("application/wasm: Content-Encoding = %q, want zstd", enc)
	}
	if got := decode(t, "zstd", rec.Body.Bytes()); got != body {
		t.Error("application/wasm: body does not round-trip")
	}
}

func TestCompress_LeavesSmallAndBinaryBodiesAlone(t *testing.T) {
	for name, h := range map[string]http.Handler{
		"small json": serveBody("application/json", `{"ok":true}`),
		"docx":       serveBody("application/vnd.openxmlformats-officedocument.wordprocessingml.document", bigJSON),
		"zip":        serveBody("application/zip", bigJSON),
	} {
		rec := get(compressed(t, h), "gzip, zstd")
		if enc := rec.Header().Get("Content-Encoding"); enc != "" {
			t.Errorf("%s: Content-Encoding = %q, want none", name, enc)
		}
	}
}

// An event stream is never compressed, and its headers reach the client as
// soon as the stream starts, not with the first event.
func TestCompress_EventStreamOpensAtOnceUncompressed(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(compressed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse, ok := StartSSE(w)
		if !ok {
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_ = sse.Event("holds", map[string]string{"pad": strings.Repeat("x", 4096)})
	})))
	defer srv.Close()
	defer close(release)

	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip, zstd")
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableCompression: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("stream headers did not arrive before the first event: %v", err)
	}
	defer resp.Body.Close()
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("event stream Content-Encoding = %q, want none", enc)
	}
	release <- struct{}{}
	br := bufio.NewReader(resp.Body)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("reading stream: %v", err)
		}
		if line == "event: holds\n" {
			return
		}
	}
}

// A handler behind the compressor can limit how long a client takes to send
// its request, whatever encoding the client accepts.
func TestCompress_ReadDeadlineReachesTheConnection(t *testing.T) {
	for _, accept := range []string{"gzip, zstd", ""} {
		t.Run("accepts "+accept, func(t *testing.T) {
			readErr := make(chan error, 1)
			srv := httptest.NewServer(compressed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(-time.Second)); err != nil {
					t.Errorf("read deadline: %v", err)
				}
				_, err := io.ReadAll(r.Body)
				readErr <- err
			})))
			defer srv.Close()

			conn, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			head := "POST / HTTP/1.1\r\nHost: test\r\nAccept-Encoding: " + accept + "\r\nContent-Length: 1000\r\n\r\n"
			if _, err := io.WriteString(conn, head); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-readErr:
				if !errors.Is(err, os.ErrDeadlineExceeded) {
					t.Errorf("read after its deadline = %v, want a passed deadline", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the read went on after its deadline")
			}
		})
	}
}

// plainWriter is a writer of a type that cannot be compared.
type plainWriter struct {
	*httptest.ResponseRecorder
	_ []int
}

// The compressor takes any writer, and a client that accepts no compressed
// answers keeps what its connection can do.
func TestCompress_AnyWriter(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	compressed(t, serveBody("application/json", bigJSON)).ServeHTTP(plainWriter{ResponseRecorder: rec}, req)
	if rec.Body.String() != bigJSON {
		t.Errorf("body has %d bytes, want %d", rec.Body.Len(), len(bigJSON))
	}

	srv := httptest.NewServer(compressed(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Errorf("write deadline: %v", err)
		}
	})))
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
