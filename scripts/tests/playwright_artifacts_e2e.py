#!/usr/bin/env python3
"""Opt-in real launcher/container check. No app stack, Docker copy, or browser storage access.

Usage: python3 -I scripts/tests/playwright_artifacts_e2e.py /absolute/path/to/leedevkit
Artifacts remain in launcher state; temporary fixture is removed.
"""
import base64
import hashlib
import json
import os
from pathlib import Path
import queue
import re
import struct
import subprocess
import sys
import tempfile
import threading
import time
import zlib


def png(data):
    assert data[:8] == b"\x89PNG\r\n\x1a\n", "not PNG"
    offset, compressed, dimensions = 8, bytearray(), None
    while offset < len(data):
        length = struct.unpack_from(">I", data, offset)[0]
        kind = data[offset + 4:offset + 8]
        payload = data[offset + 8:offset + 8 + length]
        crc = struct.unpack_from(">I", data, offset + 8 + length)[0]
        assert zlib.crc32(kind + payload) & 0xffffffff == crc, "PNG CRC mismatch"
        if kind == b"IHDR":
            dimensions = struct.unpack_from(">II", payload)
        if kind == b"IDAT":
            compressed.extend(payload)
        offset += length + 12
        if kind == b"IEND":
            break
    pixels = zlib.decompress(compressed)
    assert pixels and dimensions, "PNG pixel decoding failed"
    return dimensions


def main():
    launcher = str(Path(sys.argv[1]).resolve())
    baseline = "--baseline" in sys.argv[2:]
    with tempfile.TemporaryDirectory(prefix="pw-artifact-e2e-") as fixture:
        Path(fixture, "leedevkit.toml").write_text(
            '[project]\nname="artifact-fixture"\nnamespace="artifact-fixture"\n'
            '[mcp.playwright]\nendpoint="http://localhost"\nnetwork="none"\n'
        )
        env = os.environ.copy()
        env.pop("PLAYWRIGHT_MCP_SECRETS_FILE", None)
        process = subprocess.Popen(
            [launcher, "mcp", "playwright", "--request-timeout", "60"],
            cwd=fixture, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, text=True,
        )
        responses = queue.Queue()
        threading.Thread(target=lambda: [responses.put(line) for line in process.stdout], daemon=True).start()
        counter = 0
        retained = []

        def rpc(method, params=None):
            nonlocal counter
            counter += 1
            started = time.monotonic()
            process.stdin.write(json.dumps({"jsonrpc": "2.0", "id": counter, "method": method, "params": params or {}}) + "\n")
            process.stdin.flush()
            while True:
                wire = responses.get(timeout=90)
                result = json.loads(wire)
                if result.get("id") == counter:
                    assert "error" not in result, result
                    return result["result"], len(wire.encode()), time.monotonic() - started

        def tool(name, arguments=None):
            result, size, duration = rpc("tools/call", {"name": name, "arguments": arguments or {}})
            assert not result.get("isError"), result
            return result, size, duration

        try:
            init, _, _ = rpc("initialize", {"protocolVersion": "2024-11-05", "capabilities": {}, "clientInfo": {"name": "artifact-regression", "version": "1"}})
            if not baseline:
                assert "resources" in init["capabilities"], init
            process.stdin.write('{"jsonrpc":"2.0","method":"notifications/initialized"}\n')
            process.stdin.flush()
            tool("browser_resize", {"width": 320, "height": 200})
            tool("browser_evaluate", {"function": "() => { document.body.innerHTML = '<button style=\"width:100px;height:40px\">Artifact test</button><div style=\"height:800px\">Full page</div>'; return 'fixture ready'; }"})
            snapshot, _, _ = tool("browser_snapshot")
            text = "\n".join(block.get("text", "") for block in snapshot["content"])
            reference = re.search(r'button "Artifact test" \[ref=([^\]]+)\]', text)
            assert reference, text
            uris, report = [], []
            cases = [
                ("viewport", {"type": "png", "filename": "ảnh có dấu (viewport).png"}),
                ("full-page", {"type": "png", "fullPage": True, "filename": "full-page.png"}),
                ("element", {"type": "png", "element": "Artifact test button", "target": reference[1], "filename": "element.png"}),
                ("native-image", {"type": "png"}),
            ]
            for name, arguments in cases:
                if baseline and "filename" in arguments:
                    arguments = dict(arguments, filename="/tmp/.playwright-mcp/" + arguments["filename"])
                result, wire_size, duration = tool("browser_take_screenshot", arguments)
                images = [block for block in result["content"] if block["type"] == "image"]
                if baseline:
                    report.append({"case": name, "image_blocks": len(images), "wire_bytes": wire_size, "seconds": round(duration, 4)})
                    if images:
                        data = base64.b64decode(images[0]["data"], validate=True)
                        png(data)
                        report[-1]["bytes"] = len(data)
                    continue
                assert len(images) == 1, result
                image = base64.b64decode(images[0]["data"], validate=True)
                dimensions = png(image)
                artifacts = result["structuredContent"]["artifacts"]
                assert len(artifacts) == 1 and artifacts[0]["exported"] and artifacts[0]["viewable"], artifacts
                artifact = artifacts[0]
                assert artifact["size"] == len(image), artifact
                assert "localPath" not in artifact, "unverified client-local path"
                if name == "viewport":
                    assert dimensions == (320, 200), dimensions
                elif name == "full-page":
                    assert dimensions[1] > 200, dimensions
                elif name == "element":
                    assert dimensions == (100, 40), dimensions
                uris.append((artifact["uri"], hashlib.sha256(image).hexdigest()))
                retained.append((artifact["launcherPath"], hashlib.sha256(image).hexdigest()))
                report.append({"case": name, "dimensions": dimensions, "bytes": len(image), "wire_bytes": wire_size, "seconds": round(duration, 4), "launcherPath": artifact.get("launcherPath")})
            tool("browser_close")
            if baseline:
                print(json.dumps({"status": "BASELINE", "cases": report}))
                return
            for uri, expected_hash in uris:
                result, _, _ = rpc("resources/read", {"uri": uri})
                image = base64.b64decode(result["contents"][0]["blob"], validate=True)
                png(image)
                assert hashlib.sha256(image).hexdigest() == expected_hash, "original changed after browser_close"
            listed, _, _ = rpc("resources/list")
            assert len(listed["resources"]) >= len(cases), listed
            print(json.dumps({"status": "PASS", "cases": report, "after_browser_close": "PASS", "retrieval": "MCP image + resources/read only", "client_render": "BLOCKED: harness decodes image bytes, does not render MCP client UI"}, ensure_ascii=False))
        finally:
            process.stdin.close()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.terminate()
                process.wait(timeout=10)
            if process.returncode:
                print(process.stderr.read(), file=sys.stderr)
        if not baseline:
            for path, expected_hash in retained:
                assert hashlib.sha256(Path(path).read_bytes()).hexdigest() == expected_hash, "artifact lost after launcher/container exit"
            print(json.dumps({"after_launcher_exit": "PASS", "retention": "original files retained; no automatic cleanup"}))


if __name__ == "__main__":
    main()
