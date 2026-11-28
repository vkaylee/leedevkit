package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vkaylee/leedevkit/internal/config"
	"github.com/vkaylee/leedevkit/internal/process"
	"github.com/vkaylee/leedevkit/internal/provider"
)

func TestEnsureProjectNetworkCreateAndOwnerValidation(t *testing.T) {
	root := t.TempDir()
	project := config.Project{Namespace: "shop"}
	owner := config.ProjectNetworkOwner(project, root)
	name, _ := config.ResolveProjectNetwork(project, root)
	var commands [][]string
	_, result := ensureProjectNetwork(context.Background(), provider.Provider{
		CLI: []string{"engine"}, Capabilities: []string{"network"},
	}, project, root, nil, func(_ context.Context, req process.Request) process.Result {
		commands = append(commands, req.Args)
		if strings.Contains(strings.Join(req.Args, " "), "inspect") {
			return process.Result{ExitCode: 1}
		}
		return process.Result{}
	})
	if result != nil || len(commands) != 2 || name == "" {
		t.Fatalf("network ensure error=%v commands=%v name=%q", result, commands, name)
	}
	if !reflect.DeepEqual(commands[1], []string{"engine", "network", "create", "--label", "leedevkit.project=" + owner, name}) {
		t.Fatalf("create args = %#v", commands[1])
	}
	_, err := ensureProjectNetwork(context.Background(), provider.Provider{CLI: []string{"engine"}, Capabilities: []string{"network"}}, project, root, nil,
		func(_ context.Context, req process.Request) process.Result {
			if strings.Contains(strings.Join(req.Args, " "), "inspect") {
				return process.Result{Stdout: []byte(`[{"Labels":{"leedevkit.project":"wrong"}}]`)}
			}
			t.Fatal("created network with invalid owner")
			return process.Result{}
		})
	if err == nil || !strings.Contains(err.Error(), "different owner") {
		t.Fatalf("invalid owner err = %v", err)
	}
}

func TestEnsureProjectNetworkAcceptsConcurrentMatchingCreate(t *testing.T) {
	root := t.TempDir()
	project := config.Project{Namespace: "shop"}
	owner := config.ProjectNetworkOwner(project, root)
	calls := 0
	_, err := ensureProjectNetwork(context.Background(), provider.Provider{CLI: []string{"engine"}, Capabilities: []string{"network"}}, project, root, nil,
		func(_ context.Context, req process.Request) process.Result {
			calls++
			if calls == 1 {
				return process.Result{ExitCode: 1}
			}
			if strings.Contains(strings.Join(req.Args, " "), "create") {
				return process.Result{ExitCode: 1}
			}
			return process.Result{Stdout: []byte(`[{"Labels":{"leedevkit.project":"` + owner + `"}}]`)}
		})
	if err != nil || calls != 3 {
		t.Fatalf("concurrent ensure calls=%d err=%v", calls, err)
	}
}

func TestPrepareDevNetworkRuntimeAddsNetworkWithoutDroppingCustomNetworks(t *testing.T) {
	root := t.TempDir()
	project := config.Project{Namespace: "shop"}
	output := []byte(`{"services":{"api":{"networks":{"backend":{}}},"worker":{"networks":{}},"isolated":{"network_mode":"none"}},"networks":{"backend":{}}}`)
	calls := 0
	files, cleanup, err := prepareDevNetworkRuntime(context.Background(), provider.Provider{
		CLI: []string{"engine"}, Compose: []string{"compose"}, Capabilities: []string{"network", "config"},
	}, project, "shop-dev", root, []string{"compose.yml"}, nil, func(_ context.Context, req process.Request) process.Result {
		calls++
		joined := strings.Join(req.Args, " ")
		if strings.Contains(joined, " config ") {
			if !strings.Contains(joined, "--profile *") {
				t.Fatalf("config did not include all profiles: %v", req.Args)
			}
			return process.Result{Stdout: output}
		}
		if strings.Contains(joined, "network inspect") {
			return process.Result{ExitCode: 1}
		}
		return process.Result{}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if len(files) != 2 || filepath.Dir(files[1]) != root {
		t.Fatalf("override files = %#v", files)
	}
	data, err := os.ReadFile(files[1])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"leedevkit_project: {}", "external: true"} {
		if !strings.Contains(text, want) {
			t.Errorf("override missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "isolated:") || calls < 3 {
		t.Fatalf("network_mode service unexpectedly modified or network not created: calls=%d\n%s", calls, text)
	}
	cleanup()
	if _, err := os.Stat(files[1]); !os.IsNotExist(err) {
		t.Fatalf("override remains after cleanup: %v", err)
	}
}

func TestPrepareDevNetworkRuntimeFailsClosedOnMissingCapabilitiesAndConfig(t *testing.T) {
	root := t.TempDir()
	_, _, err := prepareDevNetworkRuntime(context.Background(), provider.Provider{Compose: []string{"compose"}}, config.Project{Namespace: "shop"}, "shop-dev", root, []string{"compose.yml"}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "capabilities") {
		t.Fatalf("missing capability err = %v", err)
	}
	_, _, err = prepareDevNetworkRuntime(context.Background(), provider.Provider{Compose: []string{"compose"}, Capabilities: []string{"network", "config"}}, config.Project{Namespace: "shop"}, "shop-dev", root, []string{"compose.yml"}, nil,
		func(_ context.Context, req process.Request) process.Result { return process.Result{ExitCode: 1} })
	if err == nil || !strings.Contains(err.Error(), "inspect dev Compose config") {
		t.Fatalf("config failure err = %v", err)
	}
}

func TestPrepareDevNetworkRuntimeSkipsNetworkModeService(t *testing.T) {
	root := t.TempDir()
	calls := 0
	files, cleanup, err := prepareDevNetworkRuntime(context.Background(), provider.Provider{Compose: []string{"compose"}, Capabilities: []string{"network", "config"}}, config.Project{Namespace: "shop"}, "shop-dev", root, []string{"compose.yml"}, nil,
		func(_ context.Context, req process.Request) process.Result {
			calls++
			return process.Result{Stdout: []byte(`{"services":{"hostnet":{"network_mode":"host"}}}`)}
		})
	if err != nil || len(files) != 1 || calls != 1 {
		t.Fatalf("network_mode prep files=%v calls=%d err=%v", files, calls, err)
	}
	cleanup()
}
