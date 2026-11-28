package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/vkaylee/leedevkit/internal/config"
	"github.com/vkaylee/leedevkit/internal/process"
	"github.com/vkaylee/leedevkit/internal/provider"
)

const projectNetworkLabel = "leedevkit.project"

func ensureProjectNetwork(ctx context.Context, providerCfg provider.Provider, projectCfg config.Project, root string, env []string, runner func(context.Context, process.Request) process.Result) (string, error) {
	if !hasCapability(providerCfg.Capabilities, "network") {
		return "", errors.New("container provider lacks network capability")
	}
	if len(providerCfg.CLI) == 0 {
		return "", errors.New("container provider CLI is required for project network")
	}
	if runner == nil {
		runner = process.Run
	}
	name, err := config.ResolveProjectNetwork(projectCfg, root)
	if err != nil {
		return "", err
	}
	owner := config.ProjectNetworkOwner(projectCfg, root)
	if owner == "" {
		return "", errors.New("project network owner cannot be resolved")
	}
	inspectArgs := append(append([]string(nil), providerCfg.CLI...), "network", "inspect", name)
	inspect := func() (bool, error) {
		var stdout, stderr bytes.Buffer
		result := runner(ctx, process.Request{Args: inspectArgs, Dir: root, Env: env, Stdout: &stdout, Stderr: &stderr})
		if result.ExitCode != 0 {
			return false, nil
		}
		data := result.Stdout
		if len(data) == 0 {
			data = stdout.Bytes()
		}
		if len(data) == 0 {
			return false, errors.New("network inspection returned no output")
		}
		var networks []struct {
			Labels map[string]string `json:"Labels"`
		}
		if err := json.Unmarshal(data, &networks); err != nil || len(networks) != 1 {
			return false, errors.New("network inspection output is invalid")
		}
		if networks[0].Labels[projectNetworkLabel] != owner {
			return false, fmt.Errorf("project network %q has different owner", name)
		}
		return true, nil
	}
	if exists, err := inspect(); exists || err != nil {
		return name, err
	}
	createArgs := append(append([]string(nil), providerCfg.CLI...), "network", "create", "--label", projectNetworkLabel+"="+owner, name)
	var createOut, createErr bytes.Buffer
	created := runner(ctx, process.Request{Args: createArgs, Dir: root, Env: env, Stdout: &createOut, Stderr: &createErr})
	if created.ExitCode == 0 {
		return name, nil
	}
	// Re-inspection accepts only a concurrent creation with matching owner label.
	if exists, err := inspect(); err != nil {
		return "", err
	} else if exists {
		return name, nil
	}
	if len(created.Stderr) == 0 {
		created.Stderr = createErr.Bytes()
	}
	return "", fmt.Errorf("create project network %q: %s", name, created.Diagnostic())
}

type devComposeServiceNetwork struct {
	NetworkMode string         `json:"network_mode"`
	Networks    map[string]any `json:"networks"`
}

func prepareDevNetworkRuntime(ctx context.Context, providerCfg provider.Provider, projectCfg config.Project, project, root string, files, env []string, runner func(context.Context, process.Request) process.Result) ([]string, func(), error) {
	if !hasCapability(providerCfg.Capabilities, "network") || !hasCapability(providerCfg.Capabilities, "config") {
		return nil, nil, errors.New("container provider lacks required network and config capabilities")
	}
	if runner == nil {
		runner = process.Run
	}
	configArgs := composeBaseArgs(providerCfg.Compose, project, files)
	configArgs = append(configArgs, "--profile", "*", "config", "--format", "json")
	var stdout, stderr bytes.Buffer
	result := runner(ctx, process.Request{Args: configArgs, Dir: root, Env: env, Stdout: &stdout, Stderr: &stderr})
	if result.ExitCode != 0 {
		if len(result.Stderr) == 0 {
			result.Stderr = stderr.Bytes()
		}
		return nil, nil, fmt.Errorf("inspect dev Compose config: %s", result.Diagnostic())
	}
	data := result.Stdout
	if len(data) == 0 {
		data = stdout.Bytes()
	}
	var compose struct {
		Services map[string]devComposeServiceNetwork `json:"services"`
		Networks map[string]any                      `json:"networks"`
	}
	if err := json.Unmarshal(data, &compose); err != nil || len(compose.Services) == 0 {
		return nil, nil, errors.New("dev Compose config is invalid or has no services")
	}
	attach := make([]string, 0, len(compose.Services))
	for serviceName, service := range compose.Services {
		if strings.TrimSpace(service.NetworkMode) == "" {
			attach = append(attach, serviceName)
		}
	}
	if len(attach) == 0 {
		return append([]string(nil), files...), func() {}, nil
	}
	name, err := ensureProjectNetwork(ctx, providerCfg, projectCfg, root, env, runner)
	if err != nil {
		return nil, nil, err
	}
	override, err := os.CreateTemp(root, ".leedevkit-dev-network-*.yml")
	if err != nil {
		return nil, nil, fmt.Errorf("create dev network override: %w", err)
	}
	key := "leedevkit_project"
	for i := 2; ; i++ {
		if _, exists := compose.Networks[key]; !exists {
			break
		}
		key = fmt.Sprintf("leedevkit_project_%d", i)
	}
	var content strings.Builder
	fmt.Fprintf(&content, "networks:\n  %s:\n    name: ", key)
	content.WriteString(strconv.Quote(name))
	content.WriteString("\n    external: true\nservices:\n")
	for _, serviceName := range sortedDevNetworkKeys(compose.Services) {
		service := compose.Services[serviceName]
		if strings.TrimSpace(service.NetworkMode) != "" {
			continue
		}
		content.WriteString("  ")
		content.WriteString(strconv.Quote(serviceName))
		content.WriteString(":\n    networks:\n")
		// Compose merges explicitly declared networks; implicit default needs preservation.
		if len(service.Networks) == 1 {
			if _, exists := service.Networks["default"]; exists {
				content.WriteString("      default: {}\n")
			}
		}
		fmt.Fprintf(&content, "      %s: {}\n", key)
	}
	if _, err := override.WriteString(content.String()); err != nil {
		_ = override.Close()
		_ = os.Remove(override.Name())
		return nil, nil, fmt.Errorf("write dev network override: %w", err)
	}
	if err := override.Close(); err != nil {
		_ = os.Remove(override.Name())
		return nil, nil, fmt.Errorf("close dev network override: %w", err)
	}
	merged := append(append([]string(nil), files...), filepath.Clean(override.Name()))
	return merged, func() { _ = os.Remove(override.Name()) }, nil
}

func sortedDevNetworkKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
