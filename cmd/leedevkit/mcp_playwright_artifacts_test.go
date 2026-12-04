package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlaywrightArtifactDelivery(t *testing.T) {
	root := t.TempDir()
	var original bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.White)
	if err := png.Encode(&original, img); err != nil {
		t.Fatal(err)
	}
	name := "ảnh có dấu.png"
	if err := os.WriteFile(filepath.Join(root, name), original.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := playwrightProxyState{opts: playwrightProxyOptions{Stdout: &out, ArtifactDir: root, ArtifactNamespace: "/tmp/session"}, pending: map[string]struct{}{"1": {}}, toolIDs: map[string]struct{}{"1": {}}, artifactCalls: map[string]string{"1": "browser_take_screenshot"}}
	s.handleResponseLine([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"[Screenshot](/tmp/session/ảnh có dấu.png)"}]}}`))
	var reply struct {
		Result struct {
			Content           []struct{ Type, Data, MimeType string }
			StructuredContent struct {
				Artifacts []struct {
					URI, LauncherPath  string
					Size               int64
					Exported, Viewable bool
				}
			}
		}
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range reply.Result.Content {
		if b.Type == "image" {
			data, err := base64.StdEncoding.DecodeString(b.Data)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := png.Decode(bytes.NewReader(data))
			if err != nil || decoded.Bounds() != img.Bounds() || !bytes.Equal(data, original.Bytes()) {
				t.Fatalf("original bytes lost: %v", err)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("screenshot result has no readable MCP image block")
	}
	if len(reply.Result.StructuredContent.Artifacts) != 1 {
		t.Fatal("missing artifact metadata")
	}
	a := reply.Result.StructuredContent.Artifacts[0]
	if !a.Exported || !a.Viewable || a.Size != int64(original.Len()) || a.LauncherPath != filepath.Join(root, name) {
		t.Fatalf("invalid metadata: %+v", a)
	}
	out.Reset()
	s.childStdin = nopWriteCloser{io.Discard}
	s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":` + strconvQuote(a.URI) + `}}`))
	if !strings.Contains(out.String(), base64.StdEncoding.EncodeToString(original.Bytes())) {
		t.Fatal("original unavailable through resources/read after capture")
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func TestPlaywrightArtifactPathBoundary(t *testing.T) {
	for _, name := range []string{"../escape.png", "/workspace/a.png", "nested/a.png", "..", "a\\b.png"} {
		t.Run(name, func(t *testing.T) {
			var out, child bytes.Buffer
			s := playwrightProxyState{opts: playwrightProxyOptions{Stdout: &out, ArtifactDir: t.TempDir(), ArtifactNamespace: "/tmp/session"}, childStdin: nopWriteCloser{&child}}
			s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"browser_take_screenshot","arguments":{"filename":` + strconvQuote(name) + `}}}`))
			if child.Len() != 0 || !strings.Contains(out.String(), "filename") {
				t.Fatalf("unsafe filename forwarded: %q / %q", child.String(), out.String())
			}
		})
	}
}
