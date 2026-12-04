package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/vkaylee/leedevkit/internal/gates"
)

var namespacePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

type Service struct {
	Language    string
	Workdir     string
	Name        string
	Dockerfile  string
	Ports       []int
	HealthCheck string
	Go          bool
	DevReload   string
}

type DevMigrate struct {
	Service       string   `toml:"service"`
	Command       []string `toml:"command"`
	StatusCommand []string `toml:"status_command"`
	Dir           string   `toml:"dir"`
	DBService     string   `toml:"db_service"`
	DBUser        string   `toml:"db_user"`
	DBName        string   `toml:"db_name"`
}

type PlaywrightMCP struct {
	Endpoint           string   `toml:"endpoint"`
	LoginPath          string   `toml:"login_path"`
	Network            string   `toml:"network"`
	Viewports          string   `toml:"viewports"`
	AccountsDoc        string   `toml:"accounts_doc"`
	SecretsFile        string   `toml:"secrets_file"`
	Image              string   `toml:"image"`
	StartupTimeout     int      `toml:"startup_timeout"`
	RequestTimeout     int      `toml:"request_timeout"`
	SessionIdleTimeout int      `toml:"session_idle_timeout"`
	ExtraArgs          []string `toml:"extra_args"`
}

// ResolveProjectNetwork returns a deterministic network name isolated by project and root.
func ResolveProjectNetwork(project Project, root string) (string, error) {
	projectName := strings.TrimSpace(project.Namespace)
	if strings.TrimSpace(root) == "" {
		return "", errors.New("project root is required to resolve project network")
	}
	canonicalRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	owner := projectNetworkOwner(projectName, canonicalRoot)
	if project.Network != "" {
		return project.Network, nil
	}
	if projectName != "" {
		return projectName + "-net", nil
	}
	return "leedevkit-" + owner[:12] + "-net", nil
}

// ProjectNetworkOwner returns a stable owner identifier for project and absolute root.
func ProjectNetworkOwner(project Project, root string) string {
	canonicalRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil || strings.TrimSpace(root) == "" {
		return ""
	}
	return projectNetworkOwner(strings.TrimSpace(project.Namespace), canonicalRoot)
}

func projectNetworkOwner(project, root string) string {
	sum := sha256.Sum256([]byte(project + "\x00" + root))
	return hex.EncodeToString(sum[:])
}

func (p Project) ServiceForLanguage(language string) (Service, bool) {
	names := make([]string, 0, len(p.Services))
	for name, service := range p.Services {
		if service.Language == language {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return Service{}, false
	}
	sort.Strings(names)
	for _, name := range names {
		if name == language {
			service := p.Services[name]
			service.Name = name
			return service, true
		}
	}
	name := names[0]
	service := p.Services[name]
	service.Name = name
	return service, true
}

// GatesForService returns gates matching phase, preferring target/service-scoped overrides over global defaults.
func (p Project) GatesForService(target, phase string) []gates.Gate {
	matchNames := map[string]bool{target: true}
	for alias, services := range p.Targets {
		if alias == target {
			for _, svc := range services {
				matchNames[svc] = true
			}
		} else if len(services) == 1 && services[0] == target {
			matchNames[alias] = true
		}
	}
	var scoped, global []gates.Gate
	for _, gate := range p.Gates {
		if gate.Phase != phase {
			continue
		}
		if gate.Target != "" {
			if matchNames[gate.Target] {
				scoped = append(scoped, gate)
			}
			continue
		}
		global = append(global, gate)
	}
	if len(scoped) > 0 {
		return scoped
	}
	return global
}

type Project struct {
	Name           string
	Namespace      string
	Network        string
	Languages      []string
	Services       map[string]Service
	Targets        map[string][]string
	Dependencies   map[string][]string
	TestEnv        map[string]string
	BuildPolicy    string
	Gates          []gates.Gate
	DefaultGoGates bool
	AutoMigrate    bool
	DevMigrate     DevMigrate
	Harnesses      []string
	PlaywrightMCP  PlaywrightMCP
}

type rawTestGate struct {
	Phase           string            `toml:"phase"`
	Command         []string          `toml:"command"`
	Mode            string            `toml:"mode"`
	WorkingDir      string            `toml:"working_dir"`
	Service         string            `toml:"service"`
	Timeout         *float64          `toml:"timeout"`
	Required        *bool             `toml:"required"`
	Condition       string            `toml:"condition"`
	FailurePolicy   string            `toml:"failure_policy"`
	Environment     []string          `toml:"environment"`
	Env             map[string]string `toml:"env"`
	RequiredEnv     []string          `toml:"required_env"`
	Requires        []string          `toml:"requires"`
	ExpectedVersion *string           `toml:"expected_version"`
	VersionCommand  []string          `toml:"version_command"`
	FixCommand      []string          `toml:"fix_command"`
	NewFindingsFlag []string          `toml:"new_findings_flag"`
	SetupCommand    []string          `toml:"setup_command"`
	TeardownCommand []string          `toml:"teardown_command"`
}

type rawServiceConfig struct {
	Lang        string `toml:"lang"`
	Workdir     string `toml:"workdir"`
	Dockerfile  string `toml:"dockerfile"`
	Ports       []int  `toml:"ports"`
	HealthCheck string `toml:"health_check"`
	Go          bool   `toml:"go"`
	DevReload   string `toml:"dev_reload"`
	Test        struct {
		Lint        any `toml:"lint"`
		Unit        any `toml:"unit"`
		Integration any `toml:"integration"`
		Coverage    any `toml:"coverage"`
	} `toml:"test"`
}

type rawProjectConfig struct {
	Languages []string `toml:"languages"`
	Project   struct {
		Name      string   `toml:"name"`
		Namespace string   `toml:"namespace"`
		Network   string   `toml:"network"`
		Languages []string `toml:"languages"`
	} `toml:"project"`
	Services map[string]rawServiceConfig `toml:"services"`
	Targets  map[string][]string         `toml:"targets"`
	Test     struct {
		BuildPolicy  string                 `toml:"build_policy"`
		Dependencies map[string][]string    `toml:"dependencies"`
		Env          map[string]string      `toml:"env"`
		Gates        map[string]rawTestGate `toml:"gates"`
	} `toml:"test"`
	Dev struct {
		AutoMigrate bool       `toml:"auto_migrate"`
		Migrate     DevMigrate `toml:"migrate"`
	} `toml:"dev"`
	AI struct {
		Harnesses []string `toml:"harnesses"`
	} `toml:"ai"`
	MCP struct {
		Playwright PlaywrightMCP `toml:"playwright"`
	} `toml:"mcp"`
	Quality struct {
		Gates map[string]gates.Gate `toml:"gates"`
		Go    struct {
			Lint        []string `toml:"lint"`
			Unit        []string `toml:"unit"`
			Integration []string `toml:"integration"`
			Generated   []string `toml:"generated"`
		} `toml:"go"`
	} `toml:"quality"`
}

func Load(path string) (Project, error) {
	project := Project{
		Services:       map[string]Service{},
		Targets:        map[string][]string{},
		Dependencies:   map[string][]string{},
		BuildPolicy:    "once",
		Gates:          gates.Defaults(),
		DefaultGoGates: true,
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return project, nil
		}
		return project, err
	}
	var raw rawProjectConfig
	if err := toml.Unmarshal(data, &raw); err != nil {
		return project, err
	}
	project.Name = strings.TrimSpace(raw.Project.Name)
	project.Namespace = strings.TrimSpace(raw.Project.Namespace)
	project.Network = strings.TrimSpace(raw.Project.Network)
	if project.Network != "" && (!namespacePattern.MatchString(project.Network) || project.Network == "host" || project.Network == "none" || project.Network == "bridge" || project.Network == "default") {
		return project, fmt.Errorf("project.network %q is invalid or reserved", project.Network)
	}
	if project.Namespace != "" && (strings.HasPrefix(project.Namespace, "pod_") || !namespacePattern.MatchString(project.Namespace)) {
		return project, fmt.Errorf("project.namespace %q must match %s", project.Namespace, namespacePattern.String())
	}
	project.AutoMigrate = raw.Dev.AutoMigrate
	project.DevMigrate = raw.Dev.Migrate
	project.Harnesses = append([]string(nil), raw.AI.Harnesses...)
	if err := loadPlaywrightConfig(&project, raw.MCP.Playwright); err != nil {
		return project, err
	}
	serviceNames := loadServices(&project, raw.Services)
	project.Languages = append([]string(nil), raw.Project.Languages...)
	if len(project.Languages) == 0 {
		project.Languages = append([]string(nil), raw.Languages...)
	}
	if raw.Targets != nil {
		project.Targets = raw.Targets
	}
	if err := loadDependencies(&project, raw.Test.Dependencies); err != nil {
		return project, err
	}
	if err := loadTestEnv(&project, raw.Test.Env); err != nil {
		return project, err
	}
	if err := loadQualityGates(&project, &raw); err != nil {
		return project, err
	}
	if err := loadServiceTestGates(&project, serviceNames, raw.Services); err != nil {
		return project, err
	}
	if err := loadExplicitTestGates(&project, raw.Test.Gates); err != nil {
		return project, err
	}
	// Automatically enable default Go integration gate when default Go gates are active
	// and [test.dependencies] declares a Go integration phase without an existing global integration gate.
	if project.DefaultGoGates && project.hasGoIntegrationDependency() && !hasGlobalPhaseGate(project.Gates, "integration") {
		project.Gates = append(project.Gates, gates.DefaultIntegration())
	}
	if len(project.TestEnv) > 0 {
		for i := range project.Gates {
			merged := make(map[string]string, len(project.TestEnv)+len(project.Gates[i].Env))
			for key, value := range project.TestEnv {
				merged[key] = value
			}
			for key, value := range project.Gates[i].Env {
				merged[key] = value
			}
			project.Gates[i].Env = merged
		}
	}
	if raw.Test.BuildPolicy != "" {
		if raw.Test.BuildPolicy != "once" && raw.Test.BuildPolicy != "phase" {
			return project, errors.New("test.build_policy must be once or phase")
		}
		project.BuildPolicy = raw.Test.BuildPolicy
	}
	return project, nil
}

func loadPlaywrightConfig(project *Project, cfg PlaywrightMCP) error {
	if err := ValidatePlaywrightMCP(cfg); err != nil {
		return err
	}
	project.PlaywrightMCP = cfg
	project.PlaywrightMCP.Endpoint = strings.TrimSpace(cfg.Endpoint)
	project.PlaywrightMCP.LoginPath = strings.TrimSpace(cfg.LoginPath)
	project.PlaywrightMCP.Network = strings.TrimSpace(cfg.Network)
	project.PlaywrightMCP.Viewports = strings.TrimSpace(cfg.Viewports)
	project.PlaywrightMCP.AccountsDoc = strings.TrimSpace(cfg.AccountsDoc)
	project.PlaywrightMCP.SecretsFile = strings.TrimSpace(cfg.SecretsFile)
	project.PlaywrightMCP.Image = strings.TrimSpace(cfg.Image)
	project.PlaywrightMCP.ExtraArgs = append([]string(nil), cfg.ExtraArgs...)
	return nil
}

func loadServices(project *Project, rawServices map[string]rawServiceConfig) []string {
	serviceNames := make([]string, 0, len(rawServices))
	for name := range rawServices {
		serviceNames = append(serviceNames, name)
	}
	sort.Strings(serviceNames)
	for _, name := range serviceNames {
		service := rawServices[name]
		lang := service.Lang
		if lang == "" && service.Go {
			lang = "go"
		}
		project.Services[name] = Service{
			Name:        name,
			Language:    lang,
			Workdir:     service.Workdir,
			Dockerfile:  service.Dockerfile,
			Ports:       append([]int(nil), service.Ports...),
			HealthCheck: service.HealthCheck,
			Go:          service.Go,
			DevReload:   service.DevReload,
		}
	}
	return serviceNames
}

func loadDependencies(project *Project, depsMap map[string][]string) error {
	if depsMap == nil {
		return nil
	}
	for key, deps := range depsMap {
		if len(deps) == 0 {
			return fmt.Errorf("test.dependencies.%s must list at least one compose service", key)
		}
		for _, dep := range deps {
			if strings.TrimSpace(dep) == "" {
				return fmt.Errorf("test.dependencies.%s must not contain empty service names", key)
			}
		}
	}
	project.Dependencies = depsMap
	return nil
}

func loadQualityGates(project *Project, raw *rawProjectConfig) error {
	selected := append([]string{}, raw.Quality.Go.Lint...)
	selected = append(selected, raw.Quality.Go.Unit...)
	selected = append(selected, raw.Quality.Go.Integration...)
	selected = append(selected, raw.Quality.Go.Generated...)
	if len(selected) == 0 {
		return nil
	}
	project.DefaultGoGates = false
	project.Gates = make([]gates.Gate, 0, len(selected))
	seen := map[string]bool{}
	for _, name := range selected {
		if seen[name] {
			continue
		}
		gate, ok := raw.Quality.Gates[name]
		if !ok {
			return fmt.Errorf("quality gate %q is not defined", name)
		}
		gate.Name = name
		if gate.FailurePolicy == "" && !gate.Required {
			gate.FailurePolicy = "optional"
		}
		gate = gates.Normalize(gate)
		if err := gates.Validate(gate); err != nil {
			return fmt.Errorf("quality gate %q is invalid: %w", name, err)
		}
		seen[name] = true
		project.Gates = append(project.Gates, gate)
	}
	return nil
}

func loadServiceTestGates(project *Project, serviceNames []string, rawServices map[string]rawServiceConfig) error {
	for _, svcName := range serviceNames {
		svc := rawServices[svcName]
		for _, spec := range []struct {
			phase string
			raw   any
		}{
			{"lint", svc.Test.Lint},
			{"unit", svc.Test.Unit},
			{"integration", svc.Test.Integration},
			{"coverage", svc.Test.Coverage},
		} {
			commands, err := parseServiceTestCommands(spec.raw)
			if err != nil {
				return fmt.Errorf("services.%s.test.%s: %w", svcName, spec.phase, err)
			}
			for idx, cmd := range commands {
				gateName := fmt.Sprintf("service-%s-%s", svcName, spec.phase)
				if len(commands) > 1 {
					gateName = fmt.Sprintf("%s-%d", gateName, idx+1)
				}
				gate := gates.Normalize(gates.Gate{
					Name:     gateName,
					Phase:    spec.phase,
					Target:   svcName,
					Service:  svcName,
					Command:  cmd,
					Required: true,
				})
				if err := gates.Validate(gate); err != nil {
					return fmt.Errorf("services.%s.test.%s is invalid: %w", svcName, spec.phase, err)
				}
				project.Gates = append(project.Gates, gate)
			}
		}
	}
	return nil
}

func loadTestEnv(project *Project, envMap map[string]string) error {
	if len(envMap) == 0 {
		return nil
	}
	copied := make(map[string]string, len(envMap))
	for name, value := range envMap {
		if !gates.IsValidEnvName(name) {
			return fmt.Errorf("test.env key %q must be a valid variable name", name)
		}
		if strings.ContainsRune(value, 0) {
			return fmt.Errorf("test.env value for %q must not contain NUL bytes", name)
		}
		copied[name] = value
	}
	project.TestEnv = copied
	return nil
}

func loadExplicitTestGates(project *Project, rawGates map[string]rawTestGate) error {
	testGateKeys := make([]string, 0, len(rawGates))
	for key := range rawGates {
		testGateKeys = append(testGateKeys, key)
	}
	sort.Strings(testGateKeys)
	for _, key := range testGateKeys {
		rawGate := rawGates[key]
		phase, targetHint, err := inferTestGatePhaseAndTarget(key, rawGate.Phase)
		if err != nil {
			return err
		}
		required := true
		if rawGate.Required != nil {
			required = *rawGate.Required
		}
		failurePolicy := rawGate.FailurePolicy
		if failurePolicy == "" && !required {
			failurePolicy = "optional"
		}
		command := append([]string(nil), rawGate.Command...)
		var structuredCommand []string
		if len(command) == 0 && phase == "integration" && project.DefaultGoGates {
			def := gates.DefaultIntegration()
			command = def.Command
			structuredCommand = def.StructuredCommand
		}
		var envCopy map[string]string
		if len(rawGate.Env) > 0 {
			envCopy = make(map[string]string, len(rawGate.Env))
			for k, v := range rawGate.Env {
				envCopy[k] = v
			}
		}
		gate := gates.Normalize(gates.Gate{
			Name:              key,
			Phase:             phase,
			Target:            targetHint,
			Command:           command,
			StructuredCommand: structuredCommand,
			Mode:              rawGate.Mode,
			WorkingDir:        rawGate.WorkingDir,
			Service:           rawGate.Service,
			Timeout:           rawGate.Timeout,
			Required:          required,
			Condition:         rawGate.Condition,
			FailurePolicy:     failurePolicy,
			Environment:       append([]string(nil), rawGate.Environment...),
			Env:               envCopy,
			RequiredEnv:       append([]string(nil), rawGate.RequiredEnv...),
			Requires:          append([]string(nil), rawGate.Requires...),
			ExpectedVersion:   rawGate.ExpectedVersion,
			VersionCommand:    append([]string(nil), rawGate.VersionCommand...),
			FixCommand:        append([]string(nil), rawGate.FixCommand...),
			NewFindingsFlag:   append([]string(nil), rawGate.NewFindingsFlag...),
			SetupCommand:      append([]string(nil), rawGate.SetupCommand...),
			TeardownCommand:   append([]string(nil), rawGate.TeardownCommand...),
		})
		if err := gates.Validate(gate); err != nil {
			return fmt.Errorf("test gate %q is invalid: %w", key, err)
		}
		if gate.Target == "" {
			project.Gates = removeGlobalPhaseGates(project.Gates, gate.Phase)
		}
		project.Gates = append(project.Gates, gate)
	}
	return nil
}

// IsRelativeWithinRoot reports whether path is a relative path that does not traverse above the project root.
func IsRelativeWithinRoot(path string) bool {
	clean := filepath.Clean(path)
	return !filepath.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator))
}

// ValidatePlaywrightEndpoint parses and validates a Playwright MCP HTTP(S) endpoint URL without credentials.
func ValidatePlaywrightEndpoint(endpoint string) (*url.URL, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("must be a valid http(s) URL")
	}
	if parsed.User != nil {
		return nil, errors.New("must not include credentials")
	}
	return parsed, nil
}

// ValidatePlaywrightMCP validates optional [mcp.playwright] project configuration fields.
func ValidatePlaywrightMCP(cfg PlaywrightMCP) error {
	if ep := strings.TrimSpace(cfg.Endpoint); ep != "" {
		if _, err := ValidatePlaywrightEndpoint(ep); err != nil {
			return fmt.Errorf("mcp.playwright.endpoint %q %w", cfg.Endpoint, err)
		}
	}
	if lp := strings.TrimSpace(cfg.LoginPath); lp != "" && !strings.HasPrefix(lp, "/") {
		return fmt.Errorf("mcp.playwright.login_path %q must start with /", cfg.LoginPath)
	}
	if ad := strings.TrimSpace(cfg.AccountsDoc); ad != "" {
		if !IsRelativeWithinRoot(ad) {
			return fmt.Errorf("mcp.playwright.accounts_doc %q must be a repository-relative path", cfg.AccountsDoc)
		}
	}
	if cfg.StartupTimeout < 0 || cfg.StartupTimeout > 300 {
		return fmt.Errorf("mcp.playwright.startup_timeout must be between 1 and 300 seconds (got %d)", cfg.StartupTimeout)
	}
	if cfg.RequestTimeout < 0 || cfg.RequestTimeout > 600 {
		return fmt.Errorf("mcp.playwright.request_timeout must be between 1 and 600 seconds (got %d)", cfg.RequestTimeout)
	}
	if cfg.SessionIdleTimeout < 0 || cfg.SessionIdleTimeout > 3600 {
		return fmt.Errorf("mcp.playwright.session_idle_timeout must be between 1 and 3600 seconds (got %d)", cfg.SessionIdleTimeout)
	}
	return nil
}

func (p Project) hasGoIntegrationDependency() bool {
	for key := range p.Dependencies {
		if !strings.HasPrefix(key, "int-") {
			continue
		}
		suffix := strings.TrimPrefix(key, "int-")
		if suffix == "go" {
			return true
		}
		if svc, ok := p.Services[suffix]; ok && svc.Language == "go" {
			return true
		}
		for _, svcName := range p.Targets[suffix] {
			if svc, ok := p.Services[svcName]; ok && svc.Language == "go" {
				return true
			}
		}
		for _, dep := range p.Dependencies[key] {
			if svc, ok := p.Services[dep]; ok && svc.Language == "go" {
				return true
			}
		}
	}
	return false
}

func hasGlobalPhaseGate(definitions []gates.Gate, phase string) bool {
	for _, gate := range definitions {
		if gate.Phase == phase && gate.Target == "" {
			return true
		}
	}
	return false
}

func removeGlobalPhaseGates(definitions []gates.Gate, phase string) []gates.Gate {
	filtered := make([]gates.Gate, 0, len(definitions))
	for _, gate := range definitions {
		if gate.Phase == phase && gate.Target == "" {
			continue
		}
		filtered = append(filtered, gate)
	}
	return filtered
}

func inferTestGatePhaseAndTarget(key, explicitPhase string) (string, string, error) {
	for _, entry := range []struct {
		exact  string
		prefix string
		phase  string
	}{
		{"integration", "int-", "integration"},
		{"unit", "unit-", "unit"},
		{"lint", "lint-", "lint"},
		{"coverage", "cov-", "coverage"},
		{"generated", "gen-", "generated"},
	} {
		if key == entry.exact {
			phase := explicitPhase
			if phase == "" {
				phase = entry.phase
			}
			return phase, "", nil
		}
		if strings.HasPrefix(key, entry.prefix) {
			phase := explicitPhase
			if phase == "" {
				phase = entry.phase
			}
			suffix := strings.TrimPrefix(key, entry.prefix)
			if suffix == "go" {
				suffix = ""
			}
			return phase, suffix, nil
		}
	}
	if explicitPhase != "" {
		return explicitPhase, "", nil
	}
	return "", "", fmt.Errorf("test gate %q must specify phase or use lint-/unit-/int- prefix", key)
}

func parseServiceTestCommands(raw any) ([][]string, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil, errors.New("must be a non-empty command array")
	}
	if _, isNested := items[0].([]any); isNested {
		commands := make([][]string, 0, len(items))
		for _, item := range items {
			nested, ok := item.([]any)
			if !ok || len(nested) == 0 {
				return nil, errors.New("each command must be a non-empty string array")
			}
			cmd, err := toStringCommand(nested)
			if err != nil {
				return nil, err
			}
			commands = append(commands, cmd)
		}
		return commands, nil
	}
	cmd, err := toStringCommand(items)
	if err != nil {
		return nil, err
	}
	return [][]string{cmd}, nil
}

func toStringCommand(items []any) ([]string, error) {
	cmd := make([]string, 0, len(items))
	for _, item := range items {
		str, ok := item.(string)
		if !ok || str == "" {
			return nil, errors.New("command arguments must be non-empty strings")
		}
		cmd = append(cmd, str)
	}
	return cmd, nil
}
