"""Measure server-side GET duration on all live pods, independently of the client."""
import json
import re
import subprocess
import sys
import time
from pathlib import Path


def kubectl(*args):
    return subprocess.check_output(
        ["kubectl", "--context", "kind-ozerov-hl", "-n", "telemetry", *args], text=True
    )


def snapshot():
    pods = json.loads(kubectl("get", "pods", "-l", "app=telemetry", "-o", "json"))
    result = {}
    for pod in pods["items"]:
        name = pod["metadata"]["name"]
        data = kubectl("get", "--raw", f"/api/v1/namespaces/telemetry/pods/{name}:8080/proxy/metrics")
        pair = {}
        for match in re.finditer(r'^telemetry_duration_seconds_(count|sum)\{code="200",method="GET"\} (\S+)', data, re.M):
            pair[match[1]] = float(match[2])
        result[name] = (pair.get('count', 0), pair.get('sum', 0))
    return result


if __name__ == "__main__":
    # Run after bench.sh while no other process reads from /analyze.
    binary = Path(sys.argv[1]).resolve()
    for mode in ("off", "on", "on", "off"):
        before = snapshot()
        subprocess.run([str(binary), "-read", "-seconds", "15", "-rps", "1000",
                        "-url", "http://127.0.0.1:18080/analyze?cache=" + mode], check=True)
        after = snapshot()
        delta = [sum(v[i] for v in after.values()) - sum(v[i] for v in before.values()) for i in [0, 1]]
        if delta[0] != 15000 or not before.keys() <= after.keys():
            print("Server sample invalid (pod turnover or concurrent reads)", flush=True)
        else:
            print(f"handler cache={mode} n={int(delta[0])} avg_ms={1000 * delta[1] / delta[0]:.5f}", flush=True)
        time.sleep(1)
