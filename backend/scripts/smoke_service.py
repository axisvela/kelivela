import argparse
import base64
import json
import sys
import time
import urllib.error
import urllib.request


def call(method, url, token, body=None, key=None):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(url, data=data, method=method)
    request.add_header("Authorization", "Bearer " + token)
    if body is not None:
        request.add_header("Content-Type", "application/json")
    if key:
        request.add_header("Idempotency-Key", key)
    try:
        with urllib.request.urlopen(request, timeout=5) as response:
            payload = response.read()
            return response.status, json.loads(payload) if payload else None
    except urllib.error.HTTPError as error:
        payload = error.read()
        raise RuntimeError(f"{method} {url}: {error.code} {payload.decode(errors='replace')}")


def wait(url, token, field, expected):
    deadline = time.time() + 5
    current = None
    while time.time() < deadline:
        _, current = call("GET", url, token)
        if current.get(field) in expected:
            return current
        time.sleep(0.05)
    raise RuntimeError(f"timeout waiting for {url}: {current}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("base_url")
    parser.add_argument("token")
    args = parser.parse_args()
    suffix = str(time.time_ns())
    base = args.base_url.rstrip("/") + "/sandbox/v1"
    status, info = call("GET", base + "/info", args.token)
    if status != 200:
        raise RuntimeError(f"info status {status}")
    status, sandbox = call("POST", base + "/sandboxes", args.token, {
        "templateId": "reference",
        "templateVersion": "1",
        "ttlSeconds": 60,
        "capabilities": ["files.read", "files.write", "files.versioned_write", "commands.execute"],
        "requirements": {"network": "deny", "isolation": "none"},
    }, "create-" + suffix)
    if status != 202:
        raise RuntimeError(f"create status {status}")
    sandbox_id = sandbox["id"]
    sandbox = wait(base + "/sandboxes/" + sandbox_id, args.token, "state", {"ready"})
    status, entry = call("PUT", base + f"/sandboxes/{sandbox_id}/files?path=note.txt", args.token, {
        "contentBase64": base64.b64encode(b"hello").decode(),
    })
    if status != 200:
        raise RuntimeError(f"write status {status}")
    status, content = call("GET", base + f"/sandboxes/{sandbox_id}/files?path=note.txt", args.token)
    if status != 200 or content["contentBase64"] != base64.b64encode(b"hello").decode():
        raise RuntimeError("file round-trip failed")
    status, operation = call("POST", base + f"/sandboxes/{sandbox_id}/operations", args.token, {
        "kind": "command",
        "argv": ["echo", "ok"],
    }, "command-" + suffix)
    if status != 202:
        raise RuntimeError(f"submit status {status}")
    operation = wait(base + "/operations/" + operation["id"], args.token, "state", {"succeeded", "failed", "canceled", "outcome_unknown"})
    if operation["state"] != "succeeded" or operation.get("exitCode") != 0:
        raise RuntimeError(f"operation failed: {operation}")
    status, _ = call("POST", base + f"/sandboxes/{sandbox_id}/close", args.token, None, "close-" + suffix)
    if status not in (200, 202):
        raise RuntimeError(f"close status {status}")
    sandbox = wait(base + "/sandboxes/" + sandbox_id, args.token, "state", {"closed"})
    print(json.dumps({
        "protocol": info["protocolVersion"],
        "sandbox": sandbox["state"],
        "operation": operation["state"],
        "stdout": operation.get("stdout"),
        "fileVersion": entry.get("version"),
    }, sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
