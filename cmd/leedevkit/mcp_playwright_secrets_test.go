package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vkaylee/leedevkit/internal/config"
)

func TestPlaywrightSecretsFile(t *testing.T) {
	root := t.TempDir()
	secretDir := t.TempDir()
	paths := []string{}
	for _, name := range []string{"configured.env", "environment.env", "cli.env"} {
		path := filepath.Join(secretDir, name)
		if err := os.WriteFile(path, []byte("EDITOR_PASSWORD=fixture-only-password\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	project := config.Project{PlaywrightMCP: config.PlaywrightMCP{Endpoint: "http://app", SecretsFile: paths[0]}}
	for _, tc := range []struct {
		name, cli, env, want string
	}{
		{"configured", "", "", paths[0]},
		{"environment", "", paths[1], paths[1]},
		{"cli", paths[2], paths[1], paths[2]},
		{"relative path", filepath.Join("..", filepath.Base(secretDir), "cli.env"), "", paths[2]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := parsePlaywrightMCPArgs([]string{"--secrets-file=" + tc.want})
			if err != nil || opts.SecretsFile != tc.want {
				t.Fatalf("parse secrets flag: %v", err)
			}
			rt, err := resolvePlaywrightMCPRuntime(root, project, playwrightCLIOptions{SecretsFile: tc.cli}, map[string]string{"PLAYWRIGHT_MCP_SECRETS_FILE": tc.env})
			if err != nil || rt.SecretsFile != tc.want {
				t.Fatalf("resolve secrets path: %v", err)
			}
			args := buildPlaywrightContainerArgs([]string{"docker"}, "test", rt)
			joined := strings.Join(args, " ")
			mount := "--mount type=bind,source=" + tc.want + ",target=/run/secrets/playwright.env,readonly"
			if !strings.Contains(joined, mount) || !strings.Contains(joined, "--secrets=/run/secrets/playwright.env") {
				t.Fatalf("missing read-only secret mount or native flag: %v", args)
			}
			for _, want := range []string{"secret names", "browser_fill_form", "browser_type", "Verify the authenticated account and role", "Do not create accounts or reset passwords"} {
				if !strings.Contains(rt.Instructions, want) {
					t.Fatalf("instructions missing %q", want)
				}
			}
			if strings.Contains(joined+rt.Instructions, "fixture-only-password") || strings.Contains(rt.Instructions, tc.want) {
				t.Fatal("secret value or host path leaked into instructions")
			}
		})
	}
	rtBuild, err := resolvePlaywrightMCPRuntime(root, project, playwrightCLIOptions{BuildOnly: true, SecretsFile: "/nonexistent/credentials.env"}, nil)
	if err != nil || rtBuild.SecretsFile != "" {
		t.Fatal("image-only builds must not depend on credentials")
	}
	if _, err := parsePlaywrightMCPArgs([]string{"--secrets-file"}); err == nil {
		t.Fatal("missing path must fail")
	}
	rt, err := resolvePlaywrightMCPRuntime(root, config.Project{}, playwrightCLIOptions{Endpoint: "http://app"}, nil)
	if err != nil || strings.Contains(strings.Join(buildPlaywrightContainerArgs([]string{"docker"}, "test", rt), " "), "--secrets=") {
		t.Fatal("unconfigured secrets must preserve existing behavior")
	}
}

func TestPlaywrightSecretsFileValidation(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	for _, tc := range []struct {
		name string
		path string
		mode os.FileMode
	}{
		{"missing", filepath.Join(external, "missing.env"), 0},
		{"directory", external, 0},
		{"inside project", filepath.Join(root, "credentials.env"), 0o600},
		{"readable by others", filepath.Join(external, "public.env"), 0o644},
		{"mount delimiter", filepath.Join(external, "comma,name.env"), 0o600},
		{"mount quote", filepath.Join(external, "quote\"name.env"), 0o600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mode != 0 {
				if err := os.WriteFile(tc.path, []byte("TEST_PASSWORD=fixture-only-password"), tc.mode); err != nil {
					t.Fatal(err)
				}
			}
			_, err := resolvePlaywrightMCPRuntime(root, config.Project{}, playwrightCLIOptions{Endpoint: "http://app", SecretsFile: tc.path}, nil)
			if err == nil {
				t.Fatal("unsafe secrets path accepted")
			}
			if strings.Contains(err.Error(), "fixture-only-password") {
				t.Fatal("secret leaked in error")
			}
		})
	}
	link := filepath.Join(external, "link.env")
	if err := os.Symlink(filepath.Join(root, "credentials.env"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := resolvePlaywrightMCPRuntime(root, config.Project{}, playwrightCLIOptions{Endpoint: "http://app", SecretsFile: link}, nil); err == nil {
		t.Fatal("symlink into project accepted")
	}
}
