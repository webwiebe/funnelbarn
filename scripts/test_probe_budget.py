#!/usr/bin/env python3
"""Asserts that every readiness and liveness probe survives a stall of the node.

ssd2 is a cheap node and stalls for a few seconds now and then (owner decision
2026-12-12, #641). A probe that fails once must not flip a pod unready or
restart it, so each probe needs a timeout of 3 s or more and a failureThreshold
of 3 or more. A probe without `timeoutSeconds` gets the kubelet default of 1 s.

Run with:  python3 -m unittest discover -s scripts -p 'test_*.py'
"""

from __future__ import annotations

import unittest
from pathlib import Path

import yaml

REPO_ROOT = Path(__file__).resolve().parent.parent
K8S = REPO_ROOT / "deploy" / "k8s"

MIN_TIMEOUT_SECONDS = 3
MIN_FAILURE_THRESHOLD = 3


def workload_files() -> list[Path]:
    files = sorted(K8S.glob("*/*deployment.yaml")) + sorted(K8S.glob("*/*statefulset.yaml"))
    return files


def probes(path: Path):
    """Yields (workload, container, kind, probe) for every probe in path."""
    for doc in yaml.safe_load_all(path.read_text()):
        if not doc or doc.get("kind") not in ("Deployment", "StatefulSet"):
            continue
        name = doc["metadata"]["name"]
        for container in doc["spec"]["template"]["spec"].get("containers", []):
            for kind in ("livenessProbe", "readinessProbe"):
                if kind in container:
                    yield name, container["name"], kind, container[kind]


class ProbeBudgetTest(unittest.TestCase):
    def test_every_workload_file_has_probes(self) -> None:
        files = workload_files()
        self.assertGreaterEqual(len(files), 9, "expected the writer, reader and web of three environments")
        for path in files:
            self.assertTrue(list(probes(path)), f"{path.relative_to(REPO_ROOT)} has no probes")

    def test_a_single_stall_never_flips_a_pod(self) -> None:
        for path in workload_files():
            for workload, container, kind, probe in probes(path):
                where = f"{path.relative_to(REPO_ROOT)} {workload}/{container} {kind}"
                self.assertGreaterEqual(
                    probe.get("timeoutSeconds", 1), MIN_TIMEOUT_SECONDS,
                    f"{where}: timeoutSeconds below {MIN_TIMEOUT_SECONDS} (unset means 1)")
                self.assertGreaterEqual(
                    probe.get("failureThreshold", 3), MIN_FAILURE_THRESHOLD,
                    f"{where}: failureThreshold below {MIN_FAILURE_THRESHOLD}")


if __name__ == "__main__":
    unittest.main()
