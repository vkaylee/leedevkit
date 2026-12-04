package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

const playwrightArtifactLimit = 32 << 20

// Only links produced by a pending browser tool can register session artifacts.
var playwrightArtifactLink = regexp.MustCompile(`\]\(([^\r\n]+)\)`)

type playwrightArtifact struct {
	ID           string `json:"id"`
	URI          string `json:"uri"`
	MIMEType     string `json:"mimeType"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	Captured     bool   `json:"captured"`
	Exported     bool   `json:"exported"`
	Viewable     bool   `json:"viewable"`
	LauncherPath string `json:"launcherPath,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Error        string `json:"error,omitempty"`
}

func newPlaywrightArtifactDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	if !filepath.IsAbs(base) {
		return "", fmt.Errorf("XDG_STATE_HOME must be absolute")
	}
	base = filepath.Join(base, "leedevkit", "artifacts")
	if strings.ContainsAny(base, ",\"\r\n") {
		return "", fmt.Errorf("artifact directory cannot contain commas, quotes or newlines")
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, "playwright-")
}

type playwrightResponseBatch struct {
	remaining int
	messages  []map[string]any
}

func (s *playwrightProxyState) collectBatchResponse(msg map[string]any) bool {
	if _, notification := msg["method"]; notification {
		return false
	}
	id, ok := canonicalMessageID(msg)
	if !ok {
		return false
	}
	group := s.responseBatches[id]
	if group == nil {
		return false
	}
	delete(s.responseBatches, id)
	group.messages = append(group.messages, msg)
	group.remaining--
	if group.remaining == 0 {
		data, _ := json.Marshal(group.messages)
		_, _ = s.opts.Stdout.Write(append(data, '\n'))
	}
	return true
}

func (s *playwrightProxyState) reply(msg map[string]any, result any, message string) {
	if _, ok := msg["id"]; !ok {
		return
	}
	response := map[string]any{"jsonrpc": "2.0", "id": msg["id"]}
	if message != "" {
		response["error"] = map[string]any{"code": -32602, "message": message}
	} else {
		response["result"] = result
	}
	if s.collectBatchResponse(response) {
		return
	}
	data, _ := json.Marshal(response)
	_, _ = s.opts.Stdout.Write(append(data, '\n'))
}

func (s *playwrightProxyState) artifactRequest(msg map[string]any) bool {
	method, _ := msg["method"].(string)
	params, _ := msg["params"].(map[string]any)
	if method == "resources/list" {
		list := []any{}
		for _, a := range s.artifacts {
			if a.Exported {
				list = append(list, map[string]any{"uri": a.URI, "name": a.Name, "mimeType": a.MIMEType, "size": a.Size})
			}
		}
		s.reply(msg, map[string]any{"resources": list}, "")
		return true
	}
	if method == "resources/read" {
		uri, _ := params["uri"].(string)
		a, ok := s.artifacts[uri]
		if !ok {
			s.reply(msg, nil, "Unknown artifact URI for this session")
			return true
		}
		data, err := s.readArtifact(a.Name)
		if err != nil {
			s.reply(msg, nil, "Artifact unavailable in launcher output directory; retained server-side file may be retried")
			return true
		}
		a.Exported, a.Size = true, int64(len(data))
		a.LauncherPath, a.Error = filepath.Join(s.opts.ArtifactDir, a.Name), ""
		s.artifacts[uri] = a
		s.reply(msg, map[string]any{"contents": []any{map[string]any{"uri": uri, "mimeType": a.MIMEType, "blob": base64.StdEncoding.EncodeToString(data)}}}, "")
		return true
	}
	if method != "tools/call" {
		return false
	}
	name, _ := params["name"].(string)
	args, _ := params["arguments"].(map[string]any)
	// ponytail: flat filenames only; add safe parent creation if nested output becomes necessary.
	if value, ok := args["filename"]; ok {
		filename, valid := value.(string)
		if !valid || filename == "" || filename == "." || filename == ".." || filepath.Base(filename) != filename || strings.ContainsAny(filename, "/\\\r\n") {
			s.reply(msg, nil, "filename must be a plain filename, not a host/workspace path or subdirectory; output namespace is "+s.opts.ArtifactNamespace+" (launcher-managed session artifacts)")
			return true
		}
		// Upstream resolves relative filenames against cwd, not outputDir.
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			s.reply(msg, nil, "cannot allocate artifact ID")
			return true
		}
		args["filename"] = s.opts.ArtifactNamespace + "/" + hex.EncodeToString(nonce[:]) + "-" + filename
	}
	id, ok := canonicalMessageID(msg)
	if ok {
		if s.artifactCalls == nil {
			s.artifactCalls = map[string]string{}
		}
		s.artifactCalls[id] = name
	}
	return false
}

func (s *playwrightProxyState) readArtifact(name string) ([]byte, error) {
	if !filepath.IsLocal(name) {
		return nil, fmt.Errorf("invalid session artifact name")
	}
	// Reject all symlinks, including links back into the root; os.Root also blocks escape races.
	part := s.opts.ArtifactDir
	for _, component := range strings.Split(name, string(filepath.Separator)) {
		part = filepath.Join(part, component)
		info, err := os.Lstat(part)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("symlink artifacts are not allowed")
		}
		if part == filepath.Join(s.opts.ArtifactDir, name) {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("artifact must be a regular file")
			}
			if info.Mode().Perm()&0444 == 0 {
				return nil, os.ErrPermission
			}
		}
	}
	root, err := os.OpenRoot(s.opts.ArtifactDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > playwrightArtifactLimit {
		return nil, fmt.Errorf("artifact must be a regular file of at most 32 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, playwrightArtifactLimit+1))
	if len(data) > playwrightArtifactLimit {
		return nil, fmt.Errorf("artifact exceeds 32 MiB")
	}
	return data, err
}

func (s *playwrightProxyState) artifactResponse(msg map[string]any, tool string) bool {
	result, ok := msg["result"].(map[string]any)
	if !ok {
		return false
	}
	if result["isError"] == true {
		return false
	}
	content, _ := result["content"].([]any)
	hasImage := false
	for _, item := range content {
		b, _ := item.(map[string]any)
		if b["type"] == "image" {
			hasImage = true
		}
	}
	seen := map[string]bool{}
	metadata := []playwrightArtifact{}
	for _, item := range content {
		block, _ := item.(map[string]any)
		text, _ := block["text"].(string)
		for _, match := range playwrightArtifactLink.FindAllStringSubmatch(text, -1) {
			path := match[1]
			prefix := s.opts.ArtifactNamespace + "/"
			if !strings.HasPrefix(path, prefix) {
				continue
			}
			name := strings.TrimPrefix(path, prefix)
			if seen[name] {
				continue
			}
			seen[name] = true
			hash := sha256.Sum256([]byte(name))
			id := hex.EncodeToString(hash[:16])
			uri := "leedevkit-artifact://" + filepath.Base(s.opts.ArtifactDir) + "/" + id
			a := playwrightArtifact{ID: id, URI: uri, Name: name, Captured: true, Viewable: tool == "browser_take_screenshot" && hasImage, MIMEType: mime.TypeByExtension(filepath.Ext(name))}
			if a.MIMEType == "" {
				a.MIMEType = "application/octet-stream"
			}
			data, err := s.readArtifact(name)
			if err != nil {
				a.Error = "capture completed; export failed in launcher filesystem; retry resources/read. Container output namespace: " + s.opts.ArtifactNamespace
				result["isError"] = true
			} else {
				if tool == "browser_take_screenshot" {
					a.MIMEType = http.DetectContentType(data)
				}
				a.Size = int64(len(data))
				a.Exported = true
				a.LauncherPath = filepath.Join(s.opts.ArtifactDir, name)
				if tool == "browser_take_screenshot" && strings.HasPrefix(a.MIMEType, "image/") {
					if dimensions, _, decodeErr := image.DecodeConfig(bytes.NewReader(data)); decodeErr == nil {
						a.Width, a.Height = dimensions.Width, dimensions.Height
					}
					// WebP is preserved without a stdlib dimension decoder.
					a.Viewable = true
					if !hasImage && a.Viewable {
						content = append(content, map[string]any{"type": "image", "mimeType": a.MIMEType, "data": base64.StdEncoding.EncodeToString(data)})
						hasImage = true
					}
				}
			}
			if s.artifacts == nil {
				s.artifacts = map[string]playwrightArtifact{}
			}
			s.artifacts[uri] = a
			metadata = append(metadata, a)
			// A container path is never advertised as a client-local link.
			text = strings.ReplaceAll(text, path, uri)
		}
		if block["type"] == "text" {
			block["text"] = text
		}
	}
	if len(metadata) == 0 {
		return false
	}
	result["content"] = content
	structured, _ := result["structuredContent"].(map[string]any)
	if structured == nil {
		structured = map[string]any{}
	}
	structured["artifacts"] = metadata
	result["structuredContent"] = structured
	status, _ := json.Marshal(map[string]any{"artifacts": metadata})
	result["content"] = append(content, map[string]any{"type": "text", "text": string(bytes.TrimSpace(status))})
	return true
}
