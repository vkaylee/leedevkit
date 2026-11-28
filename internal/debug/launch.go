package debug

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vkaylee/leedevkit/internal/process"
)

type ComposeRunner func(context.Context, []string) error

type ComposeOutputRunner func(context.Context, []string) ([]byte, error)

func ProcessComposeRunner(stdout, stderr io.Writer, input ...io.Reader) ComposeRunner {
	return func(ctx context.Context, args []string) error {
		var stdin io.Reader
		if len(input) > 0 {
			stdin = input[0]
		}
		result := process.Run(ctx, process.Request{Args: args, Stdin: stdin, Stdout: stdout, Stderr: stderr})
		if result.ExitCode != 0 {
			if result.Err != nil {
				return result.Err
			}
			return fmt.Errorf("Compose exited with code %d", result.ExitCode)
		}
		return nil
	}
}

func validateDebugCleanupOutput(data []byte) error {
	if strings.TrimSpace(string(data)) != "" {
		return fmt.Errorf("residual debug container after cleanup: %s", strings.TrimSpace(string(data)))
	}
	return nil
}

func ProcessComposeOutputRunner() ComposeOutputRunner {
	return func(ctx context.Context, args []string) ([]byte, error) {
		var stdout, stderr bytes.Buffer
		result := process.Run(ctx, process.Request{Args: args, Stdout: &stdout, Stderr: &stderr})
		if result.ExitCode != 0 {
			if result.Err != nil {
				return nil, result.Err
			}
			return nil, fmt.Errorf("Compose exited with code %d: %s", result.ExitCode, stderr.String())
		}
		return stdout.Bytes(), nil
	}
}

func ComposeBaseArgs(compose []string, environment Environment) ([]string, error) {
	if len(compose) == 0 || environment.ComposeProject == "" {
		return nil, fmt.Errorf("compose command and project are required")
	}
	args := append([]string{}, compose...)
	args = append(args, "-p", environment.ComposeProject)
	for _, file := range environment.ComposeFiles {
		args = append(args, "-f", filepath.Join(environment.ProjectRoot, file))
	}
	for _, profile := range environment.Profiles {
		args = append(args, "--profile", profile)
	}
	return args, nil
}

func ValidateComposeServices(config map[string]any, environment Environment) error {
	services, ok := config["services"].(map[string]any)
	if !ok || len(services) == 0 {
		return fmt.Errorf("Compose config has no services")
	}
	for _, service := range environment.Services {
		if _, _, found := findComposeService(services, service); !found {
			return fmt.Errorf("approved service is not in selected Compose project: %s", service.ID)
		}
	}
	return nil
}

func ValidateComposeConfig(config map[string]any, environment Environment) error {
	if err := ValidateComposeServices(config, environment); err != nil {
		return err
	}
	services := config["services"].(map[string]any)
	networks, ok := config["networks"].(map[string]any)
	if !ok {
		return fmt.Errorf("Compose config has no networks")
	}
	for _, approved := range environment.Networks {
		if _, ok := networks[approved]; !ok {
			return fmt.Errorf("approved network is not in selected Compose project: %s", approved)
		}
	}
	if len(environment.Networks) == 0 {
		if environment.ProjectNetwork == "" || environment.ProjectOwner == "" || environment.DevComposeProject == "" || environment.ComposeProject != environment.DevComposeProject {
			return fmt.Errorf("project network is only available to the selected dev Compose project")
		}
		if !hasNamedNetwork(networks, environment.ProjectNetwork) {
			return fmt.Errorf("project network is not in selected Compose project")
		}
	}
	if len(environment.Networks) == 0 && len(environment.Services) == 0 {
		return fmt.Errorf("Compose config has no approved services")
	}
	for _, service := range environment.Services {
		serviceName, serviceConfig, found := findComposeService(services, service)
		if !found {
			return fmt.Errorf("approved service is not in selected Compose project: %s", service.ID)
		}
		if len(environment.Networks) == 0 && environment.ProjectNetwork != "" && !serviceUsesNetwork(serviceConfig, networks, environment.ProjectNetwork) {
			return fmt.Errorf("approved service is not attached to project network: %s", serviceName)
		}
	}
	return nil
}

func findComposeService(services map[string]any, service Service) (string, map[string]any, bool) {
	for _, name := range append([]string{service.Host}, service.Aliases...) {
		if config, ok := services[name].(map[string]any); ok {
			return name, config, true
		}
	}
	return "", nil, false
}

func hasNamedNetwork(networks map[string]any, name string) bool {
	for key, raw := range networks {
		config, _ := raw.(map[string]any)
		if key == name || config["name"] == name {
			return true
		}
	}
	return false
}

func serviceUsesNetwork(service map[string]any, networks map[string]any, name string) bool {
	attached, ok := service["networks"].(map[string]any)
	if !ok {
		return false
	}
	for key := range attached {
		config, _ := networks[key].(map[string]any)
		if key == name || config["name"] == name {
			return true
		}
	}
	return false
}

func BuildComposeConfigArgs(compose []string, environment Environment) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	return append(args, "config", "--format", "json"), nil
}

func BuildProjectNetworkComposeConfigArgs(compose []string, environment Environment, override string) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	if override == "" {
		return nil, fmt.Errorf("project network Compose override is required")
	}
	args = append(args, "-f", override)
	return append(args, "config", "--format", "json"), nil
}

func WriteProjectNetworkComposeOverride(config map[string]any, environment Environment, directory string) (string, error) {
	if environment.ProjectNetwork == "" || environment.ProjectOwner == "" || environment.DevComposeProject == "" || environment.ComposeProject != environment.DevComposeProject {
		return "", fmt.Errorf("project network is only available to the selected dev Compose project")
	}
	services, ok := config["services"].(map[string]any)
	if !ok || len(services) == 0 {
		return "", fmt.Errorf("Compose config has no services")
	}
	key := "leedevkit_project_network"
	networks, _ := config["networks"].(map[string]any)
	for i := 2; ; i++ {
		if _, exists := networks[key]; !exists {
			break
		}
		key = fmt.Sprintf("leedevkit_project_network_%d", i)
	}
	overrideServices := map[string]any{}
	for _, service := range environment.Services {
		name, _, found := findComposeService(services, service)
		if !found {
			return "", fmt.Errorf("approved service is not in selected dev Compose project: %s", service.ID)
		}
		overrideServices[name] = map[string]any{"networks": map[string]any{key: map[string]any{}}}
	}
	if len(overrideServices) == 0 {
		return "", fmt.Errorf("approved services are required")
	}
	document := map[string]any{
		"services": overrideServices,
		"networks": map[string]any{key: map[string]any{"external": true, "name": environment.ProjectNetwork}},
	}
	data, err := json.Marshal(document)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(directory, "debug-project-network.override.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func ParseComposeConfig(data []byte) (map[string]any, error) {
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil || config == nil {
		return nil, fmt.Errorf("Compose config output is not valid JSON")
	}
	return config, nil
}

func ResolveNetworkNames(config map[string]any, environment Environment) ([]string, error) {
	networks, ok := config["networks"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Compose config has no networks")
	}
	if len(environment.Networks) == 0 {
		if environment.ProjectNetwork == "" || environment.ProjectOwner == "" || environment.DevComposeProject == "" || environment.ComposeProject != environment.DevComposeProject || !hasNamedNetwork(networks, environment.ProjectNetwork) {
			return nil, fmt.Errorf("project network is not configured for selected Compose project")
		}
		return []string{environment.ProjectNetwork}, nil
	}
	result := make([]string, 0, len(environment.Networks))
	for _, approved := range environment.Networks {
		network, ok := networks[approved].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("approved network is not in selected Compose project: %s", approved)
		}
		name := environment.ComposeProject + "_" + approved
		if configured, ok := network["name"].(string); ok && configured != "" {
			name = configured
		}
		result = append(result, name)
	}
	return result, nil
}

func BuildNetworkInspectArgs(engine []string, network string) ([]string, error) {
	if len(engine) == 0 || network == "" {
		return nil, fmt.Errorf("engine and network are required")
	}
	return append(append([]string{}, engine...), "network", "inspect", network), nil
}

func BuildComposeProjectServicePSArgs(compose []string, environment Environment, config map[string]any) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	composeServices, ok := config["services"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("Compose config has no services")
	}
	services := make([]string, 0, len(environment.Services))
	for _, service := range environment.Services {
		name, _, found := findComposeService(composeServices, service)
		if !found {
			return nil, fmt.Errorf("approved service is not in selected Compose project: %s", service.ID)
		}
		services = append(services, name)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("approved services are required")
	}
	return append(append(args, "ps", "-q"), services...), nil
}

func BuildContainerInspectArgs(engine []string, containers []string) ([]string, error) {
	if len(engine) == 0 || len(containers) == 0 {
		return nil, fmt.Errorf("engine and network containers are required")
	}
	args := append(append([]string{}, engine...), "inspect")
	return append(args, containers...), nil
}

func projectNetworkContainerIDs(data []byte) ([]string, error) {
	var network []struct {
		Name       string                     `json:"Name"`
		Containers map[string]json.RawMessage `json:"Containers"`
	}
	if err := json.Unmarshal(data, &network); err != nil || len(network) != 1 || network[0].Name == "" || len(network[0].Containers) == 0 {
		return nil, fmt.Errorf("project network container inspection is invalid or empty")
	}
	ids := make([]string, 0, len(network[0].Containers))
	for id := range network[0].Containers {
		ids = append(ids, id)
	}
	return ids, nil
}

func ValidateProjectNetworkContainers(networkData, containerData, serviceIDsData []byte, environment Environment) error {
	var network []struct {
		Name       string `json:"Name"`
		Containers map[string]struct {
			Name string `json:"Name"`
		} `json:"Containers"`
	}
	if err := json.Unmarshal(networkData, &network); err != nil || len(network) != 1 || network[0].Name == "" || len(network[0].Containers) == 0 {
		return fmt.Errorf("project network container inspection is invalid or empty")
	}
	ids := make(map[string]struct{}, len(network[0].Containers))
	for id := range network[0].Containers {
		ids[id] = struct{}{}
	}
	var containers []struct {
		ID     string `json:"Id"`
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"Config"`
	}
	if err := json.Unmarshal(containerData, &containers); err != nil || len(containers) != len(ids) {
		return fmt.Errorf("project network containers could not be verified")
	}
	var serviceIDs []string
	if err := json.Unmarshal(serviceIDsData, &serviceIDs); err != nil || len(serviceIDs) == 0 {
		return fmt.Errorf("approved service containers could not be verified")
	}
	approved := make(map[string]bool, len(serviceIDs))
	for _, id := range serviceIDs {
		if id == "" || approved[id] {
			return fmt.Errorf("approved service container IDs are invalid")
		}
		approved[id] = true
	}
	seen := make(map[string]bool, len(containers))
	for _, container := range containers {
		if _, ok := ids[container.ID]; !ok || container.Config.Labels["com.docker.compose.project"] != environment.DevComposeProject {
			return fmt.Errorf("project network contains a container outside selected Compose project")
		}
		seen[container.ID] = true
	}
	if len(seen) != len(ids) {
		return fmt.Errorf("project network containers could not be verified")
	}
	for id := range approved {
		if !seen[id] {
			return fmt.Errorf("approved service is not attached to project network")
		}
	}
	return nil
}

func ValidateNetworkOwner(data []byte, project string) error {
	var inspected []struct {
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(data, &inspected); err != nil || len(inspected) != 1 {
		return fmt.Errorf("network inspection output is invalid")
	}
	if inspected[0].Labels["com.docker.compose.project"] != project {
		return fmt.Errorf("network is not owned by selected Compose project")
	}
	return nil
}

func ValidateProjectNetworkOwner(data []byte, owner string) error {
	var inspected []struct {
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(data, &inspected); err != nil || len(inspected) != 1 {
		return fmt.Errorf("network inspection output is invalid")
	}
	if owner == "" || inspected[0].Labels["leedevkit.project"] != owner {
		return fmt.Errorf("project network owner does not match selected project")
	}
	return nil
}

func BuildDebugRunArgs(compose []string, environment Environment, override string) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(environment.ProjectRoot, environment.SourcePath)
	if err != nil || relative == ".." || len(relative) > 2 && relative[:3] == ".."+string(filepath.Separator) {
		return nil, fmt.Errorf("manifest must stay inside project root")
	}
	args = append(args, "-f", override, "--profile", "debug", "run", "--rm", "-T", "-i", "--no-deps", "--build", "leedevkit-debug", "--environment", environment.Name, "--manifest", "/workspace/"+filepath.ToSlash(relative), "--project-root", "/workspace")
	return args, nil
}

func BuildDebugCleanupArgs(compose []string, environment Environment, override string) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	return append(args, "-f", override, "rm", "--force", "--stop", "leedevkit-debug"), nil
}

func BuildDebugPSArgs(compose []string, environment Environment, override string) ([]string, error) {
	args, err := ComposeBaseArgs(compose, environment)
	if err != nil {
		return nil, err
	}
	return append(args, "-f", override, "ps", "-q", "leedevkit-debug"), nil
}

func LaunchWithValidation(ctx context.Context, environment Environment, compose, engine []string, run ComposeRunner, output ComposeOutputRunner) error {
	configArgs, err := BuildComposeConfigArgs(compose, environment)
	if err != nil {
		return err
	}
	configOutput, err := output(ctx, configArgs)
	if err != nil {
		return err
	}
	config, err := ParseComposeConfig(configOutput)
	if err != nil {
		return err
	}
	if len(environment.Networks) != 0 {
		if err := ValidateComposeConfig(config, environment); err != nil {
			return err
		}
	} else if err := ValidateComposeServices(config, environment); err != nil {
		return err
	}
	var networkOverride string
	if len(environment.Networks) == 0 {
		directory, err := os.MkdirTemp("", "leedevkit-debug-network-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(directory)
		networkOverride, err = WriteProjectNetworkComposeOverride(config, environment, directory)
		if err != nil {
			return err
		}
		networkArgs, err := BuildProjectNetworkComposeConfigArgs(compose, environment, networkOverride)
		if err != nil {
			return err
		}
		configOutput, err = output(ctx, networkArgs)
		if err != nil {
			return err
		}
		config, err = ParseComposeConfig(configOutput)
		if err != nil {
			return err
		}
		if err := ValidateComposeConfig(config, environment); err != nil {
			return err
		}
	}
	networks, err := ResolveNetworkNames(config, environment)
	if err != nil {
		return err
	}
	for _, network := range networks {
		inspect, err := BuildNetworkInspectArgs(engine, network)
		if err != nil {
			return err
		}
		networkData, err := output(ctx, inspect)
		if err != nil {
			return err
		}
		if len(environment.Networks) == 0 {
			if err := ValidateProjectNetworkOwner(networkData, environment.ProjectOwner); err != nil {
				return err
			}
			ids, err := projectNetworkContainerIDs(networkData)
			if err != nil {
				return err
			}
			containerArgs, err := BuildContainerInspectArgs(engine, ids)
			if err != nil {
				return err
			}
			containerData, err := output(ctx, containerArgs)
			if err != nil {
				return err
			}
			serviceArgs, err := BuildComposeProjectServicePSArgs(compose, environment, config)
			if err != nil {
				return err
			}
			serviceIDs, err := output(ctx, serviceArgs)
			if err != nil {
				return err
			}
			serviceIDsJSON, err := json.Marshal(strings.Fields(string(serviceIDs)))
			if err != nil {
				return err
			}
			if err := ValidateProjectNetworkContainers(networkData, containerData, serviceIDsJSON, environment); err != nil {
				return err
			}
		} else if err := ValidateNetworkOwner(networkData, environment.ComposeProject); err != nil {
			return err
		}
	}
	if len(environment.Networks) == 0 {
		compose = append(append([]string(nil), compose...), "-f", networkOverride)
	}
	return launchWithNetworks(ctx, environment, compose, run, networks, output)
}

func LaunchValidated(ctx context.Context, environment Environment, compose, engine []string, run ComposeRunner, configOutput, networkOutput []byte) error {
	if len(environment.Networks) == 0 {
		return fmt.Errorf("project network container ownership cannot be verified by this launch path")
	}
	config, err := ParseComposeConfig(configOutput)
	if err != nil {
		return err
	}
	if err := ValidateComposeConfig(config, environment); err != nil {
		return err
	}
	networks, err := ResolveNetworkNames(config, environment)
	if err != nil {
		return err
	}
	for range networks {
		if err := ValidateNetworkOwner(networkOutput, environment.ComposeProject); err != nil {
			return err
		}
	}
	return launchWithNetworks(ctx, environment, compose, run, networks)
}

func Launch(ctx context.Context, environment Environment, compose []string, run ComposeRunner) error {
	networks := append([]string(nil), environment.Networks...)
	if len(networks) == 0 {
		networks = []string{"debug"}
	}
	return launchWithNetworks(ctx, environment, compose, run, networks)
}

func launchWithNetworks(ctx context.Context, environment Environment, compose []string, run ComposeRunner, networks []string, output ...ComposeOutputRunner) (result error) {
	directory, err := os.MkdirTemp("", "leedevkit-debug-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(directory)
	image := "leedevkit-debug:go"
	override, err := WriteOverride(environment, networks, directory, image)
	if err != nil {
		return err
	}
	runArgs, err := BuildDebugRunArgs(compose, environment, override)
	if err != nil {
		return err
	}
	cleanupArgs, err := BuildDebugCleanupArgs(compose, environment, override)
	if err != nil {
		return err
	}
	psArgs, err := BuildDebugPSArgs(compose, environment, override)
	if err != nil {
		return err
	}
	if run == nil {
		return fmt.Errorf("compose runner is required")
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = run(cleanupCtx, cleanupArgs)
		if len(output) > 0 && output[0] != nil {
			if data, err := output[0](cleanupCtx, psArgs); err == nil {
				if cleanupErr := validateDebugCleanupOutput(data); cleanupErr != nil && result == nil {
					result = cleanupErr
				}
			} else if result == nil {
				result = err
			}
		} else {
			_ = run(cleanupCtx, psArgs)
		}
	}()
	return run(ctx, runArgs)
}
