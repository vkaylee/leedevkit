package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitCLIUsesLocalAssetsWithoutCreatingRuntime(t *testing.T) {
	project, assets := t.TempDir(), t.TempDir()
	for _, dir := range []string{"templates", ".agent/rules"} {
		if err := os.MkdirAll(filepath.Join(assets, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(assets, ".agent", "rules", "fixture.md"), []byte("rule"), 0o644); err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(t.TempDir(), "engine")
	if err := os.WriteFile(engine, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("[project]\nname = 'fixture'\n[container]\nprovider = 'fixture'\n[container.providers.fixture]\ncli = [%q]\ncompose = [%q]\n", engine, engine)
	if err := os.WriteFile(filepath.Join(assets, "templates", "leedevkit.default.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	t.Setenv("DEVKIT_LOCAL_PATH", assets)
	t.Setenv("LEEDEVKIT_CONTAINER_PROVIDER", "fixture")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"init"}, strings.NewReader(""), &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "Project initialized.") {
		t.Fatalf("exit=%d stderr=%q", code, stderr.String())
	}
	if got, err := os.ReadFile(filepath.Join(project, "leedevkit.toml")); err != nil || !strings.Contains(string(got), "fixture") {
		t.Fatalf("config = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(project, ".agent", "rules", "fixture.md")); err != nil || string(got) != "rule" {
		t.Fatalf("rule = %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(project, ".leedevkit")); !os.IsNotExist(err) {
		t.Fatalf("unexpected project runtime: %v", err)
	}
}

func TestInitCLIPreparesPlaywrightImage(t *testing.T) {
	for _, tc := range []struct {
		name      string
		present   bool
		buildExit int
		envImage  string
		wantCode  int
	}{
		{name: "missing image builds once"},
		{name: "existing image reused", present: true},
		{name: "environment image override", envImage: "fixture/env-playwright:1"},
		{name: "build failure reported", buildExit: 7, wantCode: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, assets := t.TempDir(), t.TempDir()
			for _, dir := range []string{".agent/rules", "container/playwright-mcp"} {
				if err := os.MkdirAll(filepath.Join(assets, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(assets, "container/playwright-mcp/Dockerfile"), []byte("FROM scratch\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			log, marker := filepath.Join(project, "engine.log"), filepath.Join(project, "image-present")
			if tc.present {
				if err := os.WriteFile(marker, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			engine := filepath.Join(project, "engine")
			script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
case "$1" in
  image) test -f %q ;;
  build) if [ %d -ne 0 ]; then exit %d; fi; touch %q ;;
  *) exit 99 ;;
esac
`, log, marker, tc.buildExit, tc.buildExit, marker)
			if err := os.WriteFile(engine, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := fmt.Sprintf("[container]\nprovider='fixture'\n[container.providers.fixture]\ncli=[%q]\ncompose=[%q]\n[mcp.playwright]\nimage='fixture/playwright:1'\n", engine, engine)
			if err := os.WriteFile(filepath.Join(project, "leedevkit.toml"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Chdir(project)
			t.Setenv("DEVKIT_LOCAL_PATH", assets)
			t.Setenv("LEEDEVKIT_CONTAINER_PROVIDER", "fixture")
			t.Setenv("PLAYWRIGHT_MCP_IMAGE", tc.envImage)
			var stdout, stderr bytes.Buffer
			if code := run([]string{"init"}, strings.NewReader(""), &stdout, &stderr); code != tc.wantCode {
				t.Fatalf("exit=%d want=%d stderr=%q", code, tc.wantCode, stderr.String())
			}
			if tc.wantCode == 0 {
				if !strings.Contains(stderr.String(), "Project initialized.") {
					t.Fatalf("missing success message: %s", stderr.String())
				}
				if code := run([]string{"init"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
					t.Fatalf("second init exit=%d stderr=%q", code, stderr.String())
				}
			} else if strings.Contains(stderr.String(), "Project initialized.") {
				t.Fatalf("false success after build failure: %s", stderr.String())
			}
			logged, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			image := firstNonEmpty(tc.envImage, "fixture/playwright:1")
			if !strings.Contains(string(logged), "image inspect "+image+"\n") {
				t.Fatalf("image not inspected: %s", logged)
			}
			wantBuilds := 1
			if tc.present {
				wantBuilds = 0
			}
			if builds := strings.Count(string(logged), "build -t "+image+" "); builds != wantBuilds {
				t.Fatalf("builds=%d want=%d commands=%s", builds, wantBuilds, logged)
			}
			if stdout.Len() != 0 {
				t.Fatalf("unexpected stdout: %s", stdout.String())
			}
		})
	}
}
