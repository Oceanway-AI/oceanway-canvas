"""CI scope for the checked-out merge tree. Unknown changes need engineering checks."""
import json
import os
import posixpath
import re
import subprocess
from pathlib import Path
from urllib.parse import unquote, urlsplit

WORKFLOW = ".github/workflows/quality.yml"
GOVERNANCE = {
    WORKFLOW, "deploy/delivery.json", ".github/check_delivery.py",
    ".github/test_check_delivery.py", ".github/ci_scope.py", ".github/test_ci_scope.py",
}
PROSE = {
    "AGENTS.md", "BUILD.md", "CONTRIBUTING.md", "design-qa.md",
    "SECURITY.md", "CODE_OF_CONDUCT.md", ".github/CI.md", ".github/CD.md",
    ".github/PULL_REQUEST_TEMPLATE.md", ".github/pull_request_template.md",
    "deploy/studio/README.md", "scripts/provider-catalog/README.md", "web/FRONTEND_FEATURE_TOGGLE.md",
    "web/src/components/conversation/IMPLEMENTATION.md", "web/src/components/conversation/README.md",
    "web/src/components/ui/README.md", "web/src/pages/projects/original/README.md",
}
GUIDE = re.compile(r"docs/(?:guides?/|runbooks/|history/)?[\w.-]+\.md")
INPUT = re.compile(r"api|schema|contract|fixture|generated|prompt|skill|snapshot|template|testdata", re.I)
HANDBOOKS = (
    "docs/verification/",
)
MACHINE = re.compile(r"(?:^|/)(?:fixtures?|generated|templates?|prompts?|skills?|testdata|schemas?|snapshots?|contracts?|openapi)(?:/|[.]|$)", re.I)


def git(*args):
    return subprocess.check_output(["git", *args])


def prose(path):
    for root in HANDBOOKS:
        if path.startswith(root) and path.endswith(".md"):
            return not MACHINE.search(path[len(root):])
    return path in PROSE or (GUIDE.fullmatch(path) is not None and not INPUT.search(path))


def engineering(workflow):
    """Compare all shared settings and downstream jobs, excluding triggers and scope steps."""
    prefix, events, rest = workflow.partition(b"\non:\n")
    shared = re.split(rb"(?m)^(?=[^ \t\r\n#])", rest, maxsplit=1)
    if not events or len(shared) != 2 or shared[1].count(b"\njobs:\n  scope:\n") != 1:
        raise ValueError("Cannot identify CI structure")
    before, steps, body = shared[1].partition(b"\n    steps:\n")
    downstream = re.search(rb"(?m)^  [\w-]+:\s*$", body)
    if not steps or not downstream:
        raise ValueError("Missing scope or engineering job")
    return prefix, before, body[downstream.start():]


def classify(base, head):
    """Return verified lightweight inputs, or None for the full workflow."""
    if not base or not re.fullmatch(r"[a-f0-9]{40}", base) or base == "0" * 40:
        return None
    if subprocess.run(["git", "cat-file", "-e", base + "^{commit}"], stderr=subprocess.DEVNULL).returncode:
        return None
    data = git("diff", "--raw", "-z", "--no-renames", "--no-ext-diff", base, head, "--")
    fields = iter(data.split(b"\0")[:-1])
    paths = []
    for record in fields:
        old, new, _, _, status = record.split()
        path = os.fsdecode(next(fields))
        if (old, new, status) not in {(b":000000", b"100644", b"A"), (b":100644", b"100644", b"M")}:
            return None
        if path == WORKFLOW:
            if status != b"M" or engineering(git("show", f"{base}:{path}")) != engineering(git("show", f"{head}:{path}")):
                return None
        elif path not in GOVERNANCE and not prose(path) and path != "README.md":
            return None
        paths.append(path)
    return paths or None


def links(text, path):
    # Cross-repository entries require the complete workspace.
    text = re.sub(r"(?ms)^ *```.*?^ *```[^\n]*|`[^`\n]*`", "", text)
    for link in re.finditer(r"\]\(\s*(?:<([^>\n]+)>|([^\s)]+))", text):
        url = urlsplit(link[1] or link[2])
        if url.scheme or url.netloc or not url.path or url.path.startswith("/"):
            continue
        dest = posixpath.normpath(posixpath.join(posixpath.dirname(path), unquote(url.path)))
        if dest not in {".", ".."} and not dest.startswith("../"):
            yield dest


def exists(ref, path):
    return subprocess.run(["git", "cat-file", "-e", f"{ref}:{path}"], stderr=subprocess.DEVNULL).returncode == 0


def check_document(head, path, base=None):
    text = git("show", f"{head}:{path}").decode("utf-8")
    if not text.strip() or "\0" in text or re.search(r"^(<<<<<<< |>>>>>>> )", text, re.M):
        raise ValueError(f"Empty, binary or conflicted document: {path!r}")
    previous = None
    for dest in set(links(text, path)):
        if exists(head, dest):
            continue
        if previous is None:
            previous = set(links(git("show", f"{base}:{path}").decode("utf-8"), path)) if base and exists(base, path) else set()
        if dest in previous and not exists(base, dest):
            print(f"Pre-existing missing reference in {path!r}: {dest!r}")
            continue
        raise ValueError(f"Broken repository link in {path!r}: {dest!r}")


def candidate(event, name, head):
    if name != "pull_request":
        return None
    pr = event["pull_request"]
    base = pr["base"]["sha"]
    if git("show", "-s", "--format=%P", head).decode().split() != [base, pr["head"]["sha"]]:
        return None
    return base


def main():
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    head = git("rev-parse", "HEAD").decode().strip()
    if head != os.environ["GITHUB_SHA"]:
        raise ValueError("Checked out a different candidate")
    base = candidate(event, os.environ["GITHUB_EVENT_NAME"], head)
    paths = classify(base, head) or []
    mode = "full"
    if base:
        changed = git("diff", "--name-only", "--no-renames", "--diff-filter=AM", "-z", base, head, "--")
        for path in map(os.fsdecode, changed.split(b"\0")[:-1]):
            if prose(path):
                check_document(head, path, base)
    if paths:
        git("diff", "--check", base, head)
        mode = "governance" if GOVERNANCE.intersection(paths) else "docs"
        # Welcome reads README as raw data. Its consumer test runs in the scope job.
        if "README.md" in paths:
            check_document(head, "README.md", base)
    print(f"candidate={head} base={base} mode={mode} inputs={paths!r}")
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print(f"mode={mode}", file=output)
        print(f"readme={str('README.md' in paths).lower()}", file=output)
        print(f"format={str(any(p.startswith('web/') for p in paths)).lower()}", file=output)


if __name__ == "__main__":
    main()
