#!/usr/bin/env python3
"""Gate tests for skipping CI jobs on main (ci_tree_proven.py and ci.yml)."""

import copy
import unittest
from pathlib import Path

import yaml

import ci_tree_proven as proven

CI = Path(__file__).resolve().parent.parent / ".github" / "workflows" / "ci.yml"
REPO, SHA, HEAD, PARENT = "o/r", "merged", "head", "parent"


def answers():
    return {
        f"repos/{REPO}/commits/{SHA}/pulls": [
            {
                "merged_at": "2026-01-01T00:00:00Z",
                "merge_commit_sha": SHA,
                "base": {"ref": "main"},
                "head": {"sha": HEAD, "repo": {"full_name": REPO}},
            }
        ],
        f"repos/{REPO}/git/commits/{SHA}": {"tree": {"sha": "t1"}, "parents": [{"sha": PARENT}]},
        f"repos/{REPO}/git/commits/{HEAD}": {"tree": {"sha": "t1"}},
        f"repos/{REPO}/compare/{PARENT}...{HEAD}": {"status": "ahead"},
        f"repos/{REPO}/commits/{HEAD}/check-runs?per_page=100": {
            "check_runs": [
                {"name": n, "conclusion": "success", "app": {"slug": "github-actions"}}
                for n in proven.REQUIRED
            ]
        },
    }


class TreeProvenTest(unittest.TestCase):
    def reason(self, change=lambda a: None):
        data = copy.deepcopy(answers())
        change(data)
        return proven.why_not_proven(REPO, SHA, fetch=data.__getitem__)

    def test_same_tree_and_green_checks_is_proven(self):
        self.assertIsNone(self.reason())

    def test_direct_push_is_not_proven(self):
        self.assertIsNotNone(self.reason(lambda a: a[f"repos/{REPO}/commits/{SHA}/pulls"].clear()))

    def test_fork_pull_request_is_not_proven(self):
        def fork(a):
            a[f"repos/{REPO}/commits/{SHA}/pulls"][0]["head"]["repo"]["full_name"] = "x/r"

        self.assertIsNotNone(self.reason(fork))

    def test_different_tree_is_not_proven(self):
        def differ(a):
            a[f"repos/{REPO}/git/commits/{HEAD}"]["tree"]["sha"] = "t2"

        self.assertIn("tree differs", self.reason(differ))

    def test_head_behind_main_is_not_proven(self):
        def behind(a):
            a[f"repos/{REPO}/compare/{PARENT}...{HEAD}"]["status"] = "diverged"

        self.assertIn("did not contain", self.reason(behind))

    def test_each_required_job_must_have_succeeded(self):
        path = f"repos/{REPO}/commits/{HEAD}/check-runs?per_page=100"
        for index, name in enumerate(proven.REQUIRED):
            for conclusion in ("failure", "skipped", "cancelled", None):
                with self.subTest(job=name, conclusion=conclusion):

                    def spoil(a, i=index, c=conclusion):
                        a[path]["check_runs"][i]["conclusion"] = c

                    self.assertIn(name, self.reason(spoil))
            with self.subTest(job=name, conclusion="absent"):
                self.assertIn(name, self.reason(lambda a, i=index: a[path]["check_runs"].pop(i)))


class WorkflowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.jobs = yaml.safe_load(CI.read_text())["jobs"]

    def test_only_the_required_jobs_can_be_skipped(self):
        skippable = {n for n, j in self.jobs.items() if "needs.tested.outputs.proven" in j.get("if", "")}
        self.assertEqual(skippable, set(proven.REQUIRED))

    def test_skippable_jobs_wait_for_the_answer_and_keep_the_fork_guard(self):
        for name in proven.REQUIRED:
            with self.subTest(job=name):
                job = self.jobs[name]
                self.assertEqual(job["needs"], "tested")
                self.assertTrue(job["if"].startswith("needs.tested.outputs.proven != 'true' && ("))
                self.assertIn("head.repo.full_name == github.repository", job["if"])

    def test_the_answer_is_only_asked_on_push(self):
        steps = self.jobs["tested"]["steps"]
        self.assertEqual(steps[-1]["if"], "github.event_name == 'push'")


if __name__ == "__main__":
    unittest.main(verbosity=2)
