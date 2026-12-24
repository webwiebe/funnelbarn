#!/usr/bin/env python3
"""Has this commit on main already passed CI on the same tree in its pull request?

Prints "true" only when every check below holds. Any doubt, including an API
error, prints "false", so CI runs in full. The reason goes to stderr.

- the commit is the merge of a pull request into main from this repository
- its tree equals the tree of the pull request head
- that head already contained the previous commit on main, so the pull request
  run tested the same tree
- every required job concluded success on that head
"""

import json
import subprocess
import sys

REQUIRED = ("go-quality", "go-test", "go-sdk", "frontend-lint", "frontend-test")


def gh_api(path):
    return json.loads(subprocess.check_output(["gh", "api", path], timeout=60))


def why_not_proven(repo, sha, fetch=gh_api):
    """Return why the commit must be tested again, or None when it need not be."""
    merged = [
        p
        for p in fetch(f"repos/{repo}/commits/{sha}/pulls")
        if p.get("merged_at")
        and p.get("merge_commit_sha") == sha
        and p["base"]["ref"] == "main"
        and (p["head"].get("repo") or {}).get("full_name") == repo
    ]
    if not merged:
        return "no pull request from this repository was merged as this commit"
    head = merged[0]["head"]["sha"]

    commit = fetch(f"repos/{repo}/git/commits/{sha}")
    if commit["tree"]["sha"] != fetch(f"repos/{repo}/git/commits/{head}")["tree"]["sha"]:
        return "the tree differs from the pull request head"
    parent = commit["parents"][0]["sha"]
    if fetch(f"repos/{repo}/compare/{parent}...{head}")["status"] != "ahead":
        return "the pull request head did not contain the previous commit on main"

    runs = fetch(f"repos/{repo}/commits/{head}/check-runs?per_page=100")["check_runs"]
    for name in REQUIRED:
        got = {
            r.get("conclusion")
            for r in runs
            if r["name"] == name and r["app"]["slug"] == "github-actions"
        }
        if got != {"success"}:
            return f"{name} did not succeed on the pull request head: {sorted(map(str, got))}"
    return None


def main(argv):
    if len(argv) != 3:
        print("usage: ci_tree_proven.py <owner/repo> <sha>", file=sys.stderr)
        return 2
    try:
        reason = why_not_proven(argv[1], argv[2])
    except Exception as err:  # any failure means: test again
        reason = f"could not check: {err}"
    if reason:
        print(f"not proven: {reason}", file=sys.stderr)
    print("false" if reason else "true")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
