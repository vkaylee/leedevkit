package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func artifactState(t *testing.T) (*playwrightProxyState, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	return &playwrightProxyState{opts: playwrightProxyOptions{Stdout: &out, ArtifactDir: t.TempDir(), ArtifactNamespace: "/tmp/session"}, pending: map[string]struct{}{"1": {}}, toolIDs: map[string]struct{}{"1": {}}, artifactCalls: map[string]string{"1": "browser_take_screenshot"}}, &out
}

func TestPlaywrightArtifactExportFailureRetryAndIsolation(t *testing.T) {
	s, out := artifactState(t)
	s.handleResponseLine([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"[Screenshot](/tmp/session/missing.png)"}]}}`))
	var reply struct {
		Result struct {
			IsError           bool
			StructuredContent struct{ Artifacts []playwrightArtifact }
		}
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	artifacts := reply.Result.StructuredContent.Artifacts
	if !reply.Result.IsError || len(artifacts) != 1 || !artifacts[0].Captured || artifacts[0].Exported || artifacts[0].LauncherPath != "" {
		t.Fatalf("capture/export status conflated: %s", out.String())
	}
	uri := artifacts[0].URI
	if strings.Contains(out.String(), "](/tmp/") {
		t.Fatal("container path advertised as readable link")
	}
	out.Reset()
	data := []byte("retry bytes")
	if err := os.WriteFile(filepath.Join(s.opts.ArtifactDir, "missing.png"), data, 0600); err != nil {
		t.Fatal(err)
	}
	s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":` + strconvQuote(uri) + `}}`))
	if !strings.Contains(out.String(), base64.StdEncoding.EncodeToString(data)) {
		t.Fatalf("cannot retry export: %s", out.String())
	}
	other, otherOut := artifactState(t)
	other.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":` + strconvQuote(uri) + `}}`))
	if !strings.Contains(otherOut.String(), "Unknown artifact URI") {
		t.Fatal("cross-session artifact read allowed")
	}
}

func TestPlaywrightArtifactReadBoundary(t *testing.T) {
	s, _ := artifactState(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("must not export"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.opts.ArtifactDir, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.readArtifact("link"); err == nil {
		t.Fatal("symlink read allowed")
	}
	for _, name := range []string{"../secret.txt", outside, "."} {
		if _, err := s.readArtifact(name); err == nil {
			t.Fatalf("invalid artifact read: %s", name)
		}
	}
	if err := os.Mkdir(filepath.Join(s.opts.ArtifactDir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(s.opts.ArtifactDir, "nested", "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.readArtifact("nested/escape/secret.txt"); err == nil {
		t.Fatal("nested symlink read allowed")
	}
	denied := filepath.Join(s.opts.ArtifactDir, "denied")
	if err := os.WriteFile(denied, []byte("private"), 0000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.readArtifact("denied"); err == nil {
		t.Fatal("permission denied not propagated")
	}
	if err := syscall.Mkfifo(filepath.Join(s.opts.ArtifactDir, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.readArtifact("fifo"); err == nil {
		t.Fatal("FIFO must fail without waiting for a writer")
	}
	large, err := os.Create(filepath.Join(s.opts.ArtifactDir, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := large.Truncate(playwrightArtifactLimit + 1); err != nil {
		t.Fatal(err)
	}
	large.Close()
	if _, err := s.readArtifact("large"); err == nil {
		t.Fatal("oversized artifact read allowed")
	}
}

func TestPlaywrightArtifactSessionDirectories(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state có dấu"))
	dirs := make(chan string, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dir, err := newPlaywrightArtifactDir()
			if err != nil {
				t.Error(err)
				return
			}
			dirs <- dir
		}()
	}
	wg.Wait()
	close(dirs)
	seen := map[string]bool{}
	for dir := range dirs {
		if seen[dir] {
			t.Fatal("concurrent sessions share root")
		}
		seen[dir] = true
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("private session mode: %v %v", info, err)
		}
	}
	if len(seen) != 8 {
		t.Fatal("missing sessions")
	}
}

func TestPlaywrightArtifactResourceRefreshesIdle(t *testing.T) {
	s, _ := artifactState(t)
	s.initialized = true
	s.opts.SessionIdleTimeout = time.Nanosecond
	s.armIdle()
	select {
	case <-s.idleCh:
	case <-time.After(time.Second):
		t.Fatal("initial idle timer did not expire")
	}
	s.opts.SessionIdleTimeout = time.Hour
	s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`))
	if s.idleCh == nil {
		t.Fatal("resource request did not rearm idle timer")
	}
	select {
	case <-s.idleCh:
		t.Fatal("resource request kept expired idle deadline")
	default:
	}
	stopTimer(s.idleTimer)
}

func TestPlaywrightArtifactPreservesLargeJSONNumbers(t *testing.T) {
	for _, batch := range []bool{false, true} {
		s, out := artifactState(t)
		var child bytes.Buffer
		s.childStdin = nopWriteCloser{&child}
		request := `{"jsonrpc":"2.0","id":9007199254740993,"method":"tools/call","params":{"name":"browser_evaluate","arguments":{"value":9007199254740993}}}`
		if batch {
			request = "[" + request + "]"
		}
		s.handleRequestLine([]byte(request))
		if strings.Count(child.String(), "9007199254740993") != 2 {
			t.Fatalf("JSON numbers changed during forwarding: %s", child.String())
		}
		s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":9007199254740993,"method":"resources/list"}`))
		if !strings.Contains(out.String(), `"id":9007199254740993`) {
			t.Fatalf("local response changed request ID: %s", out.String())
		}
	}
}

func TestPlaywrightArtifactBatchResponses(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		s, out := artifactState(t)
		var child bytes.Buffer
		s.childStdin = nopWriteCloser{&child}
		tail := `{"jsonrpc":"2.0","id":3,"method":"resources/list"}`
		if mixed {
			tail = `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`
		}
		s.handleRequestLine([]byte(`[{"jsonrpc":"2.0","id":1,"method":"resources/list"},{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"unknown"}},{"jsonrpc":"2.0","method":"resources/list"},` + tail + `]`))
		if mixed {
			if out.Len() != 0 {
				t.Fatalf("batch response emitted before upstream complete: %s", out.String())
			}
			s.handleResponseLine([]byte(`[{"jsonrpc":"2.0","id":3,"result":{"tools":[]}}]`))
		}
		var replies []map[string]any
		if err := json.Unmarshal(out.Bytes(), &replies); err != nil || len(replies) != 3 {
			t.Fatalf("expected one response array: %s / %v", out.String(), err)
		}
		if len(s.responseBatches) != 0 {
			t.Fatal("completed batch retained")
		}
	}
}

func TestPlaywrightArtifactContainerMapping(t *testing.T) {
	cfg := playwrightRuntimeConfig{Image: "fixture", ArtifactDir: "/state/ảnh có dấu", ArtifactNamespace: "/tmp/session", ExtraArgs: []string{"--output-dir=/workspace", "--image-responses=omit"}}
	args := buildPlaywrightContainerArgs([]string{"docker"}, "unrelated-name", cfg)
	joined := strings.Join(args, "\n")
	if !strings.Contains(joined, "type=bind,source=/state/ảnh có dấu,target=/tmp/session") {
		t.Fatal("missing managed output mapping")
	}
	if !strings.HasSuffix(joined, "--output-dir=/tmp/session\n--file-paths=absolute\n--image-responses=allow") {
		t.Fatal("unmanaged extra args override artifact contract")
	}
}

func TestPlaywrightArtifactFlatFilenameRemapping(t *testing.T) {
	s, _ := artifactState(t)
	var child bytes.Buffer
	s.childStdin = nopWriteCloser{&child}
	for i := 0; i < 2; i++ {
		s.handleRequestLine([]byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"browser_take_screenshot","arguments":{"filename":"ảnh (1).png"}}}`))
	}
	var paths []string
	for _, line := range strings.Split(strings.TrimSpace(child.String()), "\n") {
		var req struct {
			Params struct{ Arguments struct{ Filename string } }
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, req.Params.Arguments.Filename)
	}
	if len(paths) != 2 || paths[0] == paths[1] || !strings.HasPrefix(paths[0], "/tmp/session/") || !strings.HasSuffix(paths[0], "ảnh (1).png") {
		t.Fatalf("filename collision or namespace error: %q", paths)
	}
}
