# leedevkit

Enterprise DevKit for AI-first projects — one global CLI for testing, AI agent context, skills, and project setup.

> **Migration notice:** LeeDevKit uses one global CLI. Existing projects may need migration; back up project data and follow the migration and manual rollback steps below. Migration has been tested in isolated Linux fixtures, not representative consumer projects; compatibility remains project-specific.

LeeDevKit is migrating to one globally installed `leedevkit` CLI. The new `leedevkit init` configures project context without installing a project-local runtime.

## Install

Release binaries support Linux and macOS (amd64 and arm64). Native Windows is not supported. WSL uses the Linux binary, but has not been verified separately. If you rely on a previous Windows binary, retain the previous release and its backup before upgrading; older releases remain available for manual rollback.

Install the global CLI, then initialize a project:

```bash
curl -fsSL https://raw.githubusercontent.com/vkaylee/leedevkit/main/install.sh | bash
export PATH="${DEVKIT_HOME:-$HOME/.leedevkit}/current/bin:$PATH"
cd my-project && leedevkit init
```

The installer places the CLI under `${DEVKIT_HOME:-$HOME/.leedevkit}/current/bin`. Ensure that directory is on `PATH` before running `leedevkit`. Run `leedevkit update` to install the latest global release, or `leedevkit update vX.Y.Z` for a specific release. Updates preserve the previous release and do not modify project configuration. Release checksums detect corruption but do not authenticate the publisher.

`leedevkit init` sets up project configuration and AI context. Keep existing local files and custom content; review any proposed changes before accepting them. Initialization does not install a project-local CLI or runtime.

Init also prepares the shared Playwright MCP image using the selected container provider:
- Existing images are reused; missing images are built with Chromium Headless Shell, available for Linux amd64 and arm64 containers. The first build requires a working container engine and network access. The default image is `leedevkit-playwright-mcp:0.0.84-chromium`; custom images must provide `/usr/local/bin/leedevkit-browser` or override `--executable-path` through `extra_args`.
- Image selection: `PLAYWRIGHT_MCP_IMAGE`, then `[mcp.playwright].image`, then the built-in default. No application endpoint is needed for this step.
- Image preparation errors fail init; project files already created are preserved. Resolve the error and rerun `leedevkit init`.
- No browser container stays running; browser containers start per MCP session.

Commit `leedevkit.toml` and `leedevkit.lock` when they belong to the project. `leedevkit.lock` records skill pins. The CLI version is global, not pinned by `leedevkit.toml`; legacy `[devkit].version` entries are ignored and can be removed.

`bootstrap.sh` is a legacy setup path. New setups use the global installer and `leedevkit init`.

## Quick Start

```bash
curl -fsSL https://raw.githubusercontent.com/vkaylee/leedevkit/main/install.sh | bash
export PATH="${DEVKIT_HOME:-$HOME/.leedevkit}/current/bin:$PATH"
cd my-project
leedevkit init
leedevkit test all
```

Use the global `leedevkit` command from project directories. Do not rely on a project-local `./leedevkit` runtime.

### Skills

Built-in skills come from the global installation. Project community skills live under `.agent/skills.d/`; `leedevkit.lock` records their Git revisions. `leedevkit skills list` also reports legacy `.leedevkit/skills.d/` entries, which are not moved or deleted automatically.

## Configuration

`leedevkit init` configures project context without installing a project-local runtime. Preserve local data and review changes before accepting them. Details of files managed by initialization depend on project configuration; do not remove existing project files to initialize.

Commit `leedevkit.toml` and the skills lock file `leedevkit.lock` as appropriate for the project.

The installer does not modify shell startup files or the parent shell. Add the following path to your shell configuration and export it in the current shell:

```bash
export PATH="${DEVKIT_HOME:-$HOME/.leedevkit}/current/bin:$PATH"
```

### Playwright accounts and secrets

Use dedicated, existing development/test accounts. LeeDevKit does not create accounts or store passwords in `leedevkit.toml`. The project records role/account mappings and secret **names**; a private dotenv file holds their values.

#### 1. Create a private file outside the project

Run these commands yourself in a terminal, not through an agent. Replace `my-project` with a distinct name for this project/environment and make sure the directory is outside the project checkout:

```bash
mkdir -p "$HOME/.config/leedevkit/my-project"
chmod 700 "$HOME/.config/leedevkit/my-project"
(umask 077; set -C; : > "$HOME/.config/leedevkit/my-project/playwright.env")
```

The last command creates an empty file with owner-only permissions. It intentionally fails if the file already exists: keep the existing file and edit it, do not truncate or recreate it. Use a location accessible to the container engine; on WSL, prefer the Linux filesystem rather than a Windows-mounted directory with different permission semantics.

Open the file in your own local editor. Enter credentials from your approved secret source; do not paste real values into chat, shell commands, or agent tool calls. Example structure below uses placeholders, not working credentials:

```dotenv
EDITOR_USERNAME='replace-with-editor-username'
EDITOR_PASSWORD='replace-with-editor-password'
VIEWER_USERNAME='replace-with-viewer-username'
VIEWER_PASSWORD='replace-with-viewer-password'
```

Keep every value non-empty and each key unique. Names are case-sensitive. These values must match accounts already provisioned in the target application. Do not reuse production credentials.

**Quoting:** this file is parsed as dotenv, not as a shell script. Do not `source` it. Quote values containing spaces or `#` so comments/whitespace do not change the credential. Choose quotes that do not occur in the value:

```dotenv
# Illustrative strings only; do not use these as credentials.
SINGLE_QUOTED='example with #, $, spaces and "double quotes"'
DOUBLE_QUOTED="example with 'single quotes'"
BACKTICK_QUOTED=`example with 'single' and "double" quotes`
```

Double-quoted dotenv values interpret `\n` and `\r`; use single quotes or backticks when those sequences must remain literal. Shell escaping such as `\'` is not a general dotenv escape mechanism. For values containing all three quote delimiters or actual line breaks, use an approved secret manager's compatible dotenv export and verify its format, or provision a dedicated test password without those characters. Parser behavior comes from [dotenv](https://github.com/motdotla/dotenv#what-rules-does-the-parsing-engine-follow).

After saving, restore/check permissions without printing the contents:

```bash
chmod 600 "$HOME/.config/leedevkit/my-project/playwright.env"
ls -l "$HOME/.config/leedevkit/my-project/playwright.env"
```

Expected file permissions: `-rw-------`. Keep this file outside Git, build contexts, and uploaded test artifacts; make sure your editor does not create plaintext backups in the project.

#### 2. Document accounts using names only

Create `docs/dev-accounts.md` in the project, for example:

```markdown
# Development test accounts

| Account ID | Role | Username secret | Password secret | Purpose |
|---|---|---|---|---|
| editor-primary | editor | EDITOR_USERNAME | EDITOR_PASSWORD | Test editing permissions |
| viewer-primary | viewer | VIEWER_USERNAME | VIEWER_PASSWORD | Test read-only restrictions |

Select the least-privileged account matching the scenario.
Close the browser before switching roles; sign in again and verify identity/role.
Stop on authentication failure; do not create accounts or reset passwords.
```

This document may be committed because it contains no credential values. Role labels describe expected accounts; they do not grant or prove application permissions.

#### 3. Point project configuration at the file

Add these keys to the existing `[mcp.playwright]` table in `leedevkit.toml` (do not create a duplicate table):

```toml
[mcp.playwright]
endpoint = "http://app.local"
accounts_doc = "docs/dev-accounts.md"
secrets_file = "/absolute/private/path/playwright.env"
```

Replace the endpoint and secret-file path with your actual values. To find the absolute path, run `printf '%s\n' "$HOME/.config/leedevkit/my-project/playwright.env"` in your own terminal and copy the result into TOML. TOML paths do **not** expand `~`, `$HOME`, or `${VAR}`. Relative paths resolve from the project root; symlinks resolve before validation, and the resolved secret file must remain outside the project. Paths containing commas, double quotes, or line breaks are rejected because they cannot be passed in the supported bind-mount syntax.

Override order: CLI `--secrets-file` > `PLAYWRIGHT_MCP_SECRETS_FILE` > TOML. For a terminal override, shell expansion works before LeeDevKit receives the path:

```bash
leedevkit mcp playwright --secrets-file "$HOME/.config/leedevkit/my-project/playwright.env"
```

This command starts a stdio MCP server; it is not a standalone login check. Normally the MCP client launches it. Restart/reconnect that client's Playwright MCP server after changing the secret file, its path, or account mappings so the runtime reloads them. Image-only builds do not require the credentials file. The selected container engine must be able to bind-mount the resolved host path; a remote engine does not automatically receive local files.

#### 4. Verify login and role switching

LeeDevKit checks file type, location, and permissions without reading its contents, then mounts it read-only at `/run/secrets/playwright.env` and supplies native Playwright `--secrets`. Agents pass an exact secret name as `browser_type.text` or a `browser_fill_form` textbox field value. For example, fill the password with the literal name `EDITOR_PASSWORD`, not its value; Playwright substitutes the credential internally. Username fields can use the same mechanism.

Ask the agent to perform this check against the development application:

1. Read `accounts_doc`, select the editor account, open the login page, and sign in using the documented secret names.
2. Verify the signed-in account and its effective role using the application's UI; test one editor-only action.
3. Call `browser_close`, reopen the login page, and sign in using the viewer secret names.
4. Verify viewer identity and that the same editor-only action is denied. Do not inspect cookies or storage tokens to establish identity.

The isolated context discards the old session on `browser_close`; no browser state is persisted. Authentication failures must not trigger account creation or password resets. Upstream tests cover substitution in [form/type input and selected redacted outputs](https://github.com/microsoft/playwright/blob/018adb570c757898e7035f23e29ebb689d1d6ead/tests/mcp/secrets.spec.ts), not every possible disclosure channel.

#### Troubleshooting

| Symptom | Action |
|---|---|
| `--secrets-file` is unknown | Use a LeeDevKit build/release containing this feature. In this source checkout, run `scripts/build-local.sh` and then `./leedevkit mcp playwright ...`; building locally does not update the global CLI. |
| File is missing, is a directory, or resolves inside the project | Correct the path to an existing private regular file outside the checkout; check symlink targets. |
| Owner-only permission check fails | Run `chmod 600` on the private file; check filesystem permission support. Do not make it world-readable to fix container access. |
| Bind mount fails or runtime cannot read the file | Check the selected engine's host, file-sharing configuration, ownership, and rootless UID mapping. Remote engines need their own approved provisioning; local path validation alone cannot establish remote access. |
| Literal `EDITOR_PASSWORD` is typed or authentication fails | Unknown or empty secret names become literal input upstream. In your own editor, check exact spelling, non-empty values, quoting, account validity, and environment. Do not ask the agent to dump the file. |
| Previous credential still appears to be in use | Restart/reconnect the MCP server to reload the secret file; close the browser and sign in again. |
| Viewer still has editor access | Stop the test; verify context was closed and inspect application-side account/role configuration. Do not treat a role label in the document as authorization evidence. |

LeeDevKit does not validate dotenv contents or account correctness before startup; successful file validation is not proof of successful login.

**Security scope:** this protects against accidentally copying plaintext credentials into ordinary tool calls and responses, not against a hostile agent, compromised application, or local user with access to the runtime. The MCP process receives every secret in the supplied file; provision only dedicated development/test accounts needed for that project. Read-only mounts prevent container writes, not reads. Upstream secret redaction is not a security boundary and does not guarantee coverage of images, traces, transformed values, or every output. Harness permissions remain authoritative; never use this feature to bypass denied credential access. Project operators own secret provisioning, rotation, account permissions, and approval of this residual risk; reassess when exposing the runtime to new clients or enabling additional tools. No keychain, credential creation, or persistent browser state is added.

### Playwright artifacts

The original failure crossed three filesystems: browser/container output, the host running the MCP launcher, and the agent/client workspace. The old launcher mounted `/tmp` as disposable tmpfs without an output export; the proxy preserved tool results unchanged. Installed Playwright MCP 0.0.84 additionally suppresses its image block whenever `filename` is provided, resolves relative filenames against client workspace rather than `outputDir`, and renders links relative to that workspace unless `filePaths=absolute`. Passing an allowed-root check therefore proves neither directory existence in the container nor agent readability. Verified in installed `playwright-core/lib/coreBundle.js`: screenshot capture/save/image registration at 70096–70105; path resolution at 67451–67484; link rendering at 67982–68024. Upstream version changes require rerunning the acceptance harness.

`browser_take_screenshot` returns an original MCP image block even when `filename` is supplied. Images are not resized; PNG/JPEG metadata includes original pixel dimensions. WebP is preserved without dimension decoding. A client supporting MCP images can display the result directly. No base64 is placed in text.

- Use a plain filename, for example `ảnh có dấu (desktop).png`, or omit it. LeeDevKit adds a random prefix to explicit filenames so repeated captures do not overwrite earlier evidence. Absolute paths, traversal, and subdirectories are rejected before capture; no source-tree output is used.
- `structuredContent.artifacts` (also mirrored as JSON text for older clients) includes `id`, `uri`, `mimeType`, `name`, `size` in bytes, `captured`, `exported`, and `viewable`. `viewable` means an image block was delivered, not that the client rendered it. A failed export sets `isError` while preserving `captured: true`; retry the URI using `resources/read`.
- Call MCP `resources/list` and `resources/read {"uri":"leedevkit-artifact://..."}` for original bytes, including after `browser_close`. Native upstream has no resources API; LeeDevKit supplies these standard MCP methods, not an arbitrary file-reading tool. Clients without image rendering must support MCP resource reads or use their own artifact viewer. A client supporting neither cannot view artifacts through this integration.
- `launcherPath` is included only after the launcher reads exported bytes. It names the **launcher filesystem**, never a verified client/agent filesystem. Use `Read` only when that filesystem is shared with the agent; otherwise use MCP resources. Container paths and relative Markdown links are replaced by session URIs.
- Output is bind-mounted per session beneath `${XDG_STATE_HOME:-$HOME/.local/state}/leedevkit/artifacts/playwright-*`, mode `0700`. The container engine must share this filesystem with the launcher; remote engines without an approved shared mount are unsupported. A remote MCP client does not need a shared filesystem. Managed output/image/path flags override conflicting extra arguments.
- Files survive browser close, launcher exit, and container removal/restart. There is **no automatic cleanup or expiry**. Session URIs work only while their owning launcher session lives; reconnecting creates a different session and cannot read old session URIs. Operators own retention and must inspect and explicitly remove only completed session directories when no longer needed. Screenshots/logs/traces may contain sensitive application data; do not capture secrets.
- Linked snapshots, logs, PDFs, traces, and videos use the same registry when their backend result links them. Only registered session files can be read. Resource reads are limited to regular files at most 32 MiB; symlinks and escapes are rejected. Unlinked files are not automatically exposed.

Security boundary: the MCP client already controls browser actions; page text and tool output remain untrusted. The launcher registers only links returned by pending tools under its new, private session output root. URI lookup never accepts an arbitrary container or host path; filesystem reads use `os.Root`, reject symlinks/nonregular entries, and open nonblocking. A compromised browser/backend can still modify its own writable session outputs; this is not an immutable forensic archive. Project operators own that residual risk and retention, and must reassess before exposing the launcher to untrusted clients. Existing sandbox/permission controls remain authoritative; no allowed roots are widened.

Real-container acceptance check (requires built image and a local container engine; no application stack or DB):

```bash
scripts/build-local.sh
python3 -I scripts/tests/playwright_artifacts_e2e.py "$PWD/leedevkit"
```

This checks viewport/full-page/element/native-image capture, PNG CRC and pixel decompression, identical resource bytes after browser close, and persisted bytes after launcher/container exit. It reports client UI rendering separately as `BLOCKED`; a JSON response or container-local file alone is not proof of rendering. Pass `--baseline` after the launcher path to measure an older launcher (uses its container output namespace, does not claim artifact delivery).

Opt-in real-client vision check (billed model call, explicit approval required before running):

```bash
python3 -I scripts/tests/playwright_client_image_probe.py "$PWD/leedevkit"
```

The probe uses the client's configured model with a $1 cap, `permission-mode=dontAsk`, no built-in tools, and only screenshot/close MCP permissions. A fixture adapter draws an unpredictable six-character code into canvas pixels before forwarding the real screenshot tool call; the code is not present in the prompt or tool text. The client must read it from the returned image. No source, application data, or browser credentials are sent. This verifies vision ingestion by the print client, not interactive UI rendering. On 2026-12-04, Claude Code 2.1.336 passed with one screenshot call, zero Bash/Read calls, one original 640×240 PNG image block, and a correct visual code; reported cost was $0.06119. No persistent permission settings were changed.

Measured on a 320×200 disposable fixture: explicit-filename viewport payload increased from 416 bytes without image to 5,446 bytes with the original 2,910-byte PNG and metadata; native-image payload increased from 4,355 to 5,326 bytes (same image bytes). Viewport call measured 15.0 ms before / 12.4 ms after; native-image 34.7 / 34.9 ms. These single samples establish payload cost, not a latency guarantee. Native image blocks are reused without a second encode; filename-only results require one file read and one base64 encode. No preview or new dependency is introduced.

## Migrating existing projects

1. Back up uncommitted and untracked project data, including `.leedevkit/skills.d/`, `.venv`, wrappers, custom rules and `leedevkit.lock`. Record the current working tree and executable version.
2. Install the global CLI, add it to `PATH`, and verify `command -v leedevkit` and `leedevkit version`. Run `leedevkit init` from the project root.
3. Review the project diff and untracked files. Init creates `leedevkit.toml` only if absent and copies missing rule files; it does not overwrite existing files or move legacy skills. Keep `leedevkit.lock`, which records skill revisions. Do not delete old runtimes or wrappers automatically.
4. Update project scripts and CI to invoke global `leedevkit` only after validating their behavior. Keep backups until consumers and rollback have been verified.

Project rollback is not automated: restore selected project files from the backup or Git, taking care not to overwrite later changes. Global update retains previous version directories. To roll back, request the exact previous version through the current global CLI, then verify active version and command path:

```bash
leedevkit update vX.Y.Z
leedevkit version
command -v leedevkit
```

The updater verifies the downloaded archive checksum and validates the release integrity manifest before switching `current`. Keep project backups and verify compatibility: older binaries may not understand newer project state. Rollback remains manual; migration and rollback have only been tested in isolated Linux fixtures, not representative consumer projects.

If an interrupted install leaves `${DEVKIT_HOME:-$HOME/.leedevkit}/.install.lock`, first verify no install or update is running and inspect the lock. Only then remove an empty stale lock directory with `rmdir`; never remove an active lock. `SIGKILL` or a system crash can leave one behind.

## Project Structure

Project contents vary by configuration. Common project-owned files include:

- `leedevkit.toml` — project configuration
- `leedevkit.lock` — skill pins
- `.agent/` — project AI context, where configured
- `.claude/`, `.cursor/`, or other harness context — where configured

The global CLI is installed separately from project files. `init` does not install a project-local runtime.

## Container providers

Provider selection precedence:

```text
--container-provider > CONTAINER_PROVIDER > host-local config > leedevkit.toml > docker
```

Repository config stays portable:

```toml
[container]
provider = "docker"

[container.providers.docker]
cli = ["docker"]
compose = ["docker", "compose"]

# Explicit declaration only. LeeDevKit does not infer Kiri compatibility.
[container.providers.kiri]
cli = ["kiri"]
compose = ["kiri", "compose"]
capabilities = ["compose", "config", "up", "down", "ps", "logs", "exec", "run"]
```

Host-local overrides live at `$XDG_CONFIG_HOME/leedevkit/config.toml`, or
`~/.config/leedevkit/config.toml` when `XDG_CONFIG_HOME` is unset. Use this file
for absolute executable paths, local socket/endpoint settings, and secret
references. Do not commit credentials. This configuration slice selects and
validates declarations only; provider adapters and capability enforcement must
exist before runtime commands can use a non-default provider.

## leedevkit.toml

```toml

[project]
name = "MyProject"
namespace = "myproject"
languages = ["rust", "typescript"]

[services.apiserver]
dockerfile = "./apiserver"
lang = "rust"
ports = [3000]

[services.webdashboard]
dockerfile = "./webdashboard"
lang = "typescript"
ports = [5173]

[targets]
api = ["apiserver", "agent-main"]
web = ["webdashboard"]
all = ["apiserver", "agent-main", "webdashboard"]

# Optional Compose services to start and health-check for each lifecycle mode.
# Values are Compose service names from the project's Compose file.
[test.dependencies]
# "int-go" = ["postgres"]
# "int-api" = ["postgres", "redis"]

# For Go-only projects:
# languages = ["go"]
# [targets]
# go = ["go"]
# all = ["go"]

# For Rust-only projects (no web, no DB):
# See "Rust-Only Project" section below or templates/leedevkit.rust.toml

[ai]
harnesses = ["claude"]         # configure active targets: claude, codex, cursor, gemini
rules_dir = ".agent/rules"
override_manifest = ".agent/overrides.yaml"
# Optional: route unset Claude Code subagent models by task complexity.
# Init/update wires .claude/settings.json and .mcp.json automatically.
[ai.model_routing]
enabled = false
default_model = "sonnet"

[addons.skills]
skills = [
    # { url = "https://github.com/author/skill.git", version = "main" },
]
```

## Testing

```bash
leedevkit test go --lint-only   # focused Go lint
leedevkit test go --unit-only   # focused Go unit tests
leedevkit test all              # all configured targets/phases
leedevkit test all --json        # stable final JSON report
leedevkit test all --json-stream --quiet  # JSONL events; logs stay in .test_logs/
```

Human mode streams parallel task output as `[task-name]` lines and tees it to `.test_logs/`. `--quiet` suppresses live task output but keeps complete task logs for failure diagnosis. JSONL streams emit `run_started`, `phase_started`, `phase_finished`, and `run_finished` events; skipped phases also emit start and finish events.

For TypeScript services, configure phase dependencies such as `unit-web`, `e2e-web`, and `lint-web` in `[test.dependencies]` and corresponding Compose profiles. Web phases run `bun run test`, `bun run test:e2e`, and `bun run lint`, `bun run type-check`, `bun run check-i18n`. Web targets reject `--pattern`, `--coverage`, `--fix`, and `--base-ref`.

### Configuring Go DB integration tests & isolation

Go services with `int-*` in `[test.dependencies]` automatically enable `go test -tags=integration ./...` (or explicit `[test.gates.<key>]` / `[services.<name>.test]` overrides).

```toml
# leedevkit.toml
[project]
name = "MyApp"
namespace = "myapp"
languages = ["go"]

[services.apiserver]
lang = "go"
workdir = "apiserver"

[targets]
api = ["apiserver"]
all = ["apiserver"]

[test.dependencies]
# Last service in each list is the runner container; keys match Compose profiles.
unit-api = ["apiserver"]
int-api = ["postgres", "redis", "apiserver"]
lint-api = ["apiserver"]

[test.env]
# Optional base static env vars applied to all test gates (gate `env` wins).
TZ = "UTC"

[test.gates.int-api]
# `command` is optional for Go integration gates (inherits `go test -tags=integration ./...`).
setup_command = ["go", "run", "./cmd/migrate", "up"]   # runs inside disposable test container before tests
env = { MYAPP_DB_INTEGRATION = "1" }                   # injected via process env + `-e KEY` (never in argv)
environment = ["GOFLAGS"]                              # pass-through host env var names only
required_env = ["MYAPP_DB_INTEGRATION", "DATABASE_URL"] # fail closed if missing in gate.env, host env, or Compose service env
```

```yaml
# .compose/docker-compose.test.yml (volume conventions)
volumes:
  # Omit fixed `name:` for disposable DB volumes so parallel runs stay isolated per run.
  postgres_test_data: {}
  # Mark intentional shared caches `external: true` to avoid ownership warnings.
  go_mod_cache:
    name: myapp_go_mod_cache
    external: true
```

Behavior summary:
- **Env propagation & secrets**: `env` values travel via subprocess `Env` with `-e KEY` only on `argv` (never `-e KEY=VALUE`). Diagnostics redact URI credentials (`postgres://`, `redis://`, `https://`, etc.) and secret key/value pairs.
- **Fail-closed checks**: `required_env` is verified against `gate.env` → host env → Compose `services.<svc>.environment` before `setup_command` or tests run. Missing required env, failed `setup_command`, unresolvable declared phases, or unexpected required-phase skips exit non-zero and never report `passed`.
- **Per-run isolation & locking**: Each `leedevkit test` run uses an isolated `<namespace>-test-<runid>` Compose project (exporting `LEEDEVKIT_TEST_PROJECT` and `COMPOSE_PROJECT_NAME`) and refuses dev stacks (`<namespace>-dev`, `leedevkit-dev`, `$LEEDEVKIT_DEV_PROJECT`). Pinned `LEEDEVKIT_TEST_PROJECT` runs and non-external fixed-name volumes acquire exclusive locks and fail closed on concurrent overlap. Pre-existing foreign-owned fixed volumes are mounted `external: true` via a temporary override without deleting user data. Automatic teardown never runs `down -v`; prune stale ephemeral test volumes only with `leedevkit doctor --prune-volumes`.
- **Distinct phase reporting**: `Unit Tests`, `Integration Tests`, and `Linting` report independent `passed`/`failed`/`blocked`/`skipped` statuses; overall `status: "passed"` and exit `0` require every required phase to pass.

For hermetic non-test commands (codegen, typecheck, build, `go generate`), use `leedevkit exec`:

```bash
leedevkit exec webdashboard -- bun run gen-api
leedevkit exec webdashboard -- bun run type-check
leedevkit exec apiserver -- go generate ./...
```

## Debug MCP

LeeDevKit provides optional generic, read-only Debug MCP over stdio. It requires explicit validated environment configuration; it never infers Compose projects or attaches to every host network.

Configure a versioned `[debug]` manifest in `leedevkit.toml` (see `templates/leedevkit.default.toml`), then launch:

```bash
leedevkit debug mcp --environment <environment>
```

Configure an MCP client with placeholders only:

```json
{
  "mcpServers": {
    "project-debug": {
      "command": "leedevkit",
      "args": ["debug", "mcp", "--environment", "<environment>"]
    }
  }
}
```

Tools: `debug_environment`, `service_health`, `http_get`, `recent_logs`, `database_schema`, and approved `database_query` templates. Resources: `debug://runbook`, `debug://safety`, `debug://environment`, `debug://capabilities`, `debug://evidence`. Prompt: `debug_incident`.

Debug MCP rejects shell execution, writes, migrations, arbitrary URLs/networks, host filesystem/socket access, credentials, cookies/tokens, unapproved paths, cross-environment access, and production selection. Responses and diagnostics are bounded and redacted. Existing task-assessor MCP remains unchanged.

```bash
leedevkit dev up
leedevkit dev restart apiserver   # restart & wait for Compose + /health readiness
leedevkit dev watch apiserver     # watch Go files & auto-restart on changes
leedevkit dev migrate             # apply pending SQL migrations & check checksum drift
leedevkit dev migrate status      # inspect applied/pending/drifted migrations
leedevkit dev down
leedevkit doctor                  # check config, runtime, optional host tools, legacy artifacts
leedevkit doctor --fix            # repair rules, CLAUDE.md markers, and _orchestrator.py wrappers
```

`doctor` reports optional host CLI availability on `PATH`, including code search, data processing, shell linting and formatting, security, and benchmarking tools. Missing optional tools do not affect its exit status. Language toolchains and language servers run in project containers and are not checked on the host. PATH checks do not verify versions, tool health, MCP servers, or browser automation.

See `leedevkit skills --help` for supported skill operations.

## Go-Only Project

For Go modules, `leedevkit init` detects `go.mod` and scaffolds Go config automatically.

```bash
cd my-go-project
leedevkit init
leedevkit test go                 # gofmt + go vet + go test
leedevkit test go --coverage      # Go coverage report
leedevkit run go test ./...       # Run Go command in container
```

Generated config uses built-in `container/go/` image. Override toolchain with `GO_VERSION=1.24` or `[services.go] go_version = "1.24"`.
Use `leedevkit test go --lint-only --fix` to rewrite formatting. Go package tests run in unit phase; integration phase runs only configured integration gates.

### Go quality gates

Existing Go projects keep `gofmt`, `go vet ./...`, and `go test ./...` defaults. Add project-owned gates without LeeDevKit knowing tool, database, or migration details:

```toml
[quality.go]
lint = ["gofmt", "go-vet", "staticcheck"]
unit = ["go-test", "go-test-race"]
integration = ["go-test-integration"]

[quality.gates.staticcheck]
phase = "lint"
command = ["staticcheck", "./..."]
working_dir = "server"
service = "go"
required = false

[quality.gates.go-test-race]
phase = "unit"
command = ["go", "test", "-race", "./..."]
working_dir = "server"
service = "go"

[quality.gates.go-test-integration]
phase = "integration"
command = ["go", "test", "-tags=integration", "-count=1", "./..."]
working_dir = "server"
service = "go"
requires = ["infra-db"]
```

Gate commands use argument-list config and existing container runner. Missing configured tools fail the gate; LeeDevKit never downloads tools. `required = false` keeps optional failures visible without failing phase. `--base-ref <git-ref>` records resolved commit and changed paths; new-findings filtering remains gate-specific.

Generated freshness checks use same generic gate model:

```toml
[quality.generated]
command = ["generator", "diff"]
working_dir = "server"
service = "go"
```

Check commands do not rewrite source. A separate `fix_command` must be declared before `--fix` can alter files.

Test lifecycle startup omits `--build` by default so Compose builds images only when missing and reuses existing images across runs. Pass `--build` to force a rebuild: `[test].build_policy = "once"` (default) passes `--build` on the first phase startup per `leedevkit test` invocation, while `"phase"` passes `--build` on every phase. Pin explicit `image:` names on services in `.compose/docker-compose.test.yml` so isolated test projects reuse built images instead of creating per-run tags. Compose/BuildKit reuses unchanged image layers and no forced `build --pull` runs. Frontend `bun_init` runs `bun install --frozen-lockfile` on every startup when provided by project Compose, with its healthcheck blocking tests on failure.

### Lifecycle dependencies

Configure services that must start and pass healthchecks for a lifecycle mode:

```toml
[test.dependencies]
"int-go" = ["postgres"]
```

The key is LeeDevKit lifecycle mode. Values are service names in the project's
Compose file. LeeDevKit starts the mode's primary service and listed dependencies
in the same isolated Compose project. Providers declaring `wait` delegate ordering
and health readiness to Compose via `up --wait --wait-timeout 120`; older providers
use bounded compatibility checks. Add Compose `depends_on` conditions and
healthchecks when dependency ordering matters. Missing configuration preserves
existing behavior. Unit and lint modes do not start these services unless
configured for that exact mode. For a chain, list each required service explicitly,
for example `"int-go" = ["A", "B", "C", "D"]`.

## Rust-Only Project

For Rust libraries, CLI tools, or any crate that doesn't need a web frontend or database.
No Dockerfile or docker-compose.yml setup required — the devkit provides defaults.

```bash
cd my-rust-crate
leedevkit init                 # detects Cargo.toml and scaffolds Rust config
leedevkit test all             # cargo fmt → clippy → nextest → llvm-cov
```

### Project files

`leedevkit init` configures the project for Rust using the global CLI. It does not install a project-local CLI or runtime. Preserve existing project files and local data while reviewing initialization changes.

### leedevkit.toml (Rust-only)

```toml
[project]
name = "MyRustCrate"
namespace = "myrustcrate"
languages = ["rust"]

[services.rust]
lang = "rust"
cargo = true
# rust_version = "1.83"    # optional — pin Rust version (default: 1.85)
# No dockerfile needed — devkit uses built-in container/rust/Dockerfile
# No ports — library/CLI projects don't expose network ports

[targets]
all = ["rust"]
```

### Overriding the container image

To add system dependencies (e.g., `libpq-dev` for diesel):

```bash
# Create your own Dockerfile at project root
# Create .compose/docker-compose.test.yml (takes priority over devkit default)
mkdir -p .compose
```

The devkit resolves Compose files in priority order:
1. `.compose/docker-compose.test.yml` (your override, if present)
2. Matching built-in language default, when available. Consult CLI help for current behavior.

See `container/README.md` for full architecture details.

## .agent/overrides.yaml

```yaml
replace: []   # devkit rules to replace entirely
add: []       # project-only rules
extend: []    # append to devkit rules (both loaded)
```

## AI Agent Context & Multi-Harness Adapters

LeeDevKit projects the single source of truth in `.agent/` (rules, skills, agents, workflows) into each target coding harness:

| Harness | Generated / Managed Path | Discovery Mechanism |
|---|---|---|
| **Claude Code** | `.claude/skills/`, `.claude/agents/`, `CLAUDE.md` | Relative symlinks + managed context block |
| **Codex / Copilot / Aider / Cline** | `AGENTS.md` | Root instruction file with managed marker block and skill index |
| **Cursor** | `.cursor/rules/leedevkit.mdc` | Project rule file with `alwaysApply: true` |
| **Gemini CLI** | `GEMINI.md` | Root instruction file with inlined context and skill index |
| **Pi** | `.pi/skills/`, `AGENTS.md` | Native Pi skills + managed project context |
| **Oh My Pi** | `.omp/skills/`, `.omp/agents/`, `.omp/AGENTS.md` | Native OMP skills, task agents, and context |

Configure active harnesses in `leedevkit.toml`:

```toml
[ai]
harnesses = ["claude", "codex", "cursor", "gemini", "pi", "omp"]
rules_dir = ".agent/rules"
override_manifest = ".agent/overrides.yaml"

```
Managed files use delimiter comments (`<!-- leedevkit:start -->` ... `<!-- leedevkit:end -->`) so custom instructions outside the block survive re-sync. Pi and OMP skill directories contain managed relative symlinks; user files with conflicting names are preserved.

Context is split by responsibility: core safety and scope in the base context, executable facts in project configuration/CI, behavior verification in `development-workflow.md`, execution/coverage gates in `testing-standards.md`, and domain guidance loaded only for matching risks. Rulebooks do not override harness permissions or select an application's auth, database, or operational architecture.

Consumer projects resolve the base under `.leedevkit/templates/CLAUDE.base.md`; the LeeDevKit source checkout uses `templates/CLAUDE.base.md`. Generated Claude hook/MCP commands follow the same source-versus-installed layout. Process control uses the active harness's capabilities, not blanket bans on shell syntax or forced log redirection. Existing configured isolation wrappers still apply.

Use harness-native skill discovery when available; load relevant skill bodies only. Scenario checks should keep Q&A lightweight, verify observable behavior for small fixes, and load authorization, migration, or release controls only when those risks apply. A dry-run is not test evidence, even if its machine summary reports success.

The context cleanup reduced the base template from 92 lines / 5,448 bytes to 37 lines / 3,119 bytes, and the 26 rulebooks from 1,636 lines / 105,297 bytes to 936 lines / 71,333 bytes. These are on-disk sizes, not measured injected tokens. Claude and OMP use native discovery without a duplicated full skill index; Pi retains the same fallback index as Codex because both manage `AGENTS.md`.

## Skills

`leedevkit.lock` records skill pins. Use `leedevkit skills --help` for available commands. Skill storage locations and update behavior depend on implementation details not specified here.

## LeeDevKit development project

This repository uses Go package tests and project-owned Compose gates.

```toml
[project]
name = "leedevkit"
languages = ["go", "bash"]

[targets]
all = ["go"]
go = ["go"]
```

```bash
leedevkit test go --lint-only   # focused Go checks
leedevkit test go --unit-only   # Go package tests
leedevkit test all              # full configured pipeline
```

## License

MIT
