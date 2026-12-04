#!/usr/bin/env python3
"""Opt-in billed Claude Code vision probe; max $1, bypass disabled.

python3 -I scripts/tests/playwright_client_image_probe.py /absolute/path/to/leedevkit
Only generated canvas pixels are sent to the model, never app data or source.
"""
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile


def serve(launcher, fixture):
    backend = subprocess.Popen(
        [launcher, "mcp", "playwright"], cwd=fixture,
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=sys.stderr, text=True,
    )
    internal_id = 1000000

    def exchange(request):
        backend.stdin.write(json.dumps(request) + "\n")
        backend.stdin.flush()
        while True:
            line = backend.stdout.readline()
            if not line:
                raise RuntimeError("backend closed before response")
            reply = json.loads(line)
            if reply.get("id") == request["id"] and "method" not in reply:
                return reply
            # This fixture client advertises no roots or other callbacks.
            if "method" in reply and "id" in reply:
                backend.stdin.write(json.dumps({"jsonrpc": "2.0", "id": reply["id"], "error": {"code": -32601, "message": "Not supported by fixture"}}) + "\n")
                backend.stdin.flush()

    def setup_tool(name, arguments):
        nonlocal internal_id
        internal_id += 1
        result = exchange({"jsonrpc": "2.0", "id": internal_id, "method": "tools/call", "params": {"name": name, "arguments": arguments}})
        if "error" in result or result.get("result", {}).get("isError"):
            raise RuntimeError("fixture setup failed")

    try:
        prepared = False
        for line in sys.stdin:
            request = json.loads(line)
            method = request.get("method")
            if "id" not in request:
                backend.stdin.write(line)
                backend.stdin.flush()
                continue
            params = request.get("params", {})
            if method == "tools/call" and params.get("name") == "browser_take_screenshot" and not prepared:
                code = "".join(secrets.choice("ABCDEFGHJKLMNPQRSTUVWXYZ23456789") for _ in range(6))
                Path(fixture, "expected.txt").write_text(code)
                setup_tool("browser_resize", {"width": 640, "height": 240})
                function = "() => { document.body.innerHTML = '<canvas width=620 height=200></canvas>'; const c=document.querySelector('canvas').getContext('2d'); c.fillStyle='#fff'; c.fillRect(0,0,620,200); c.fillStyle='#111'; c.font='bold 76px monospace'; c.fillText(" + json.dumps(code) + ", 32, 130); return 'Canvas fixture ready'; }"
                setup_tool("browser_evaluate", {"function": function})
                prepared = True
            reply = exchange(request)
            if method == "tools/list" and "result" in reply:
                reply["result"]["tools"] = [tool for tool in reply["result"].get("tools", []) if tool["name"] in ("browser_take_screenshot", "browser_close")]
            if method == "tools/call" and params.get("name") == "browser_take_screenshot":
                result = reply.get("result", {})
                evidence = {"image_blocks": sum(b.get("type") == "image" for b in result.get("content", [])), "artifacts": result.get("structuredContent", {}).get("artifacts", []), "isError": result.get("isError", False)}
                Path(fixture, "delivery.json").write_text(json.dumps(evidence))
            print(json.dumps(reply), flush=True)
    finally:
        backend.stdin.close()
        try:
            backend.wait(timeout=10)
        except subprocess.TimeoutExpired:
            backend.terminate()
            backend.wait(timeout=10)


def main():
    launcher = str(Path(sys.argv[1]).resolve())
    script = str(Path(__file__).resolve())
    with tempfile.TemporaryDirectory(prefix="pw-client-vision-") as fixture:
        Path(fixture, "leedevkit.toml").write_text('[project]\nname="vision-fixture"\nnamespace="vision-fixture"\n[mcp.playwright]\nendpoint="http://localhost"\nnetwork="none"\n')
        config = {"mcpServers": {"artifact_probe": {"command": sys.executable, "args": ["-I", script, "--serve", launcher, fixture]}}}
        env = os.environ.copy()
        env.pop("CLAUDECODE", None)
        for key in ("PLAYWRIGHT_MCP_SECRETS_FILE", "PLAYWRIGHT_MCP_ENDPOINT", "PLAYWRIGHT_MCP_NETWORK", "PLAYWRIGHT_MCP_VIEWPORTS", "PLAYWRIGHT_MCP_ACCOUNTS_DOC"):
            env.pop(key, None)
        command = ["claude", "-p", "--max-budget-usd", "1", "--permission-mode", "dontAsk", "--permission-prompts", "none", "--tools", "", "--allowedTools", "mcp__artifact_probe__browser_take_screenshot", "mcp__artifact_probe__browser_close", "--strict-mcp-config", "--mcp-config", json.dumps(config), "--no-session-persistence", "--output-format", "stream-json", "--verbose", "--system-prompt", "You are a visual test observer. Follow the user task using only the supplied screenshot tool. Do not use any other files, commands, network or tools.", "Call browser_take_screenshot once with type png and filename probe.png. Read the six-character code visible in the returned IMAGE pixels. Reply with only that code. Do not infer from metadata or request file access. If image is unavailable reply BLOCKED."]
        result = subprocess.run(command, cwd=fixture, env=env, capture_output=True, text=True, timeout=180)
        events = []
        for line in result.stdout.splitlines():
            try:
                events.append(json.loads(line))
            except ValueError:
                pass
        expected_path = Path(fixture, "expected.txt")
        expected = expected_path.read_text() if expected_path.exists() else None
        final = next((event for event in reversed(events) if event.get("type") == "result"), {})
        answer = final.get("result", "").strip()
        calls = [block.get("name") for event in events if event.get("type") == "assistant" for block in event.get("message", {}).get("content", []) if block.get("type") == "tool_use"]
        init = next((event for event in events if event.get("type") == "system" and event.get("subtype") == "init"), {})
        delivery_path = Path(fixture, "delivery.json")
        delivery = json.loads(delivery_path.read_text()) if delivery_path.exists() else {}
        passed = result.returncode == 0 and expected is not None and answer == expected and delivery.get("image_blocks") == 1 and calls == ["mcp__artifact_probe__browser_take_screenshot"] and init.get("permissionMode") == "dontAsk"
        report = {"status": "PASS" if passed else "BLOCKED", "permission_mode": init.get("permissionMode"), "bypass": False, "built_in_tools": [], "tool_calls": calls, "image_blocks": delivery.get("image_blocks", 0), "visual_code_matches": answer == expected if expected else False, "cost_usd": final.get("total_cost_usd"), "client_version": init.get("claude_code_version"), "client_ui_render": "not tested; print client vision ingestion only", "artifacts": delivery.get("artifacts", [])}
        if not passed:
            report["client_result"] = answer
            report["stderr"] = result.stderr[-2000:]
            report["result_type"] = final.get("subtype")
        print(json.dumps(report, ensure_ascii=False))
        return 0 if passed else 1


if __name__ == "__main__":
    if sys.argv[1] == "--serve":
        serve(sys.argv[2], sys.argv[3])
    else:
        raise SystemExit(main())
