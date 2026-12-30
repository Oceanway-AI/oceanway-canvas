"""Run from the repo root with python3 .github/test_ci_scope.py."""
import os
import tempfile
import unittest
from pathlib import Path

from ci_scope import GOVERNANCE, WORKFLOW, candidate, check_document, classify, engineering, git, prose


class Scope(unittest.TestCase):
    def test_paths(self):
        for path in ["docs/openapi/spec.md", "docs/contracts.md", "docs/generated.md",
                     ".github/workflows/build.yml", ".github/ci_scope.py", "pnpm-lock.yaml",
                     "web/src/content/README.md", "backend/builtin/x/SKILL.md", "docs/input.mdx",
                     "docs/verification/input.json", "vendor/example/README.md", "unknown.md",
                     "CHANGELOG.md"]:
            self.assertFalse(prose(path), path)
        for path in ["fixtures/data.md", "generated/document.md", "prompt.md", "templates/SKILL.md"]:
            self.assertFalse(prose("docs/verification/" + path), path)
        for path in ["AGENTS.md", "docs/guide.md", ".github/CI.md", "docs/verification/run/notes.md"]:
            self.assertTrue(prose(path), path)

    def test_native_steps_and_environment_are_inputs(self):
        workflow = Path(WORKFLOW).read_bytes()
        expected = engineering(workflow)
        self.assertEqual(engineering(workflow.replace(b"    steps:\n", b"    steps:\n      # audit\n", 1)), expected)
        self.assertNotEqual(engineering(workflow + b"      - run: echo new-step\n"), expected)
        self.assertNotEqual(engineering(workflow.replace(b"permissions:\n", b"env:\n  MODE: changed\npermissions:\n")), expected)
        for path in GOVERNANCE:
            self.assertTrue(Path(path).is_file(), path)
            if path.endswith(".py"):
                self.assertIn(path.encode(), workflow)
        self.assertIn(b"  workflow_dispatch:", workflow)
        self.assertIn(b'bun test ./web/test/welcome-contributors.test.ts', workflow)
        self.assertIn(b'scripts/check-changed-formatting.mjs', workflow)
        self.assertIn(b'  workflow_call:', workflow)
        self.assertIn(b'tags: ["v*"]', workflow)
        self.assertIn(b"  pull_request:", workflow)
        self.assertIn(b"ready_for_review", workflow)
        self.assertIn(b"startsWith(github.workflow_ref,", workflow)
        self.assertNotIn(b"branches: [main]", workflow)
        self.assertNotIn(b"      - main\n", workflow)

    def test_complete_merge_tree_and_earlier_failures(self):
        original = Path.cwd()
        workflow = Path(WORKFLOW).read_bytes()
        with tempfile.TemporaryDirectory() as tmp:
            try:
                os.chdir(tmp)
                git("init", "-q")
                git("config", "user.name", "CI")
                git("config", "user.email", "ci@example.invalid")
                git("config", "commit.gpgsign", "false")

                def commit():
                    git("add", "-A")
                    git("commit", "-qm", "fixture")
                    return git("rev-parse", "HEAD").decode().strip()

                wf = Path(WORKFLOW)
                wf.parent.mkdir(parents=True)
                wf.write_bytes(workflow)
                doc = Path("AGENTS.md")
                doc.write_text("[historical](gone.md)\n")
                base = commit()
                doc.write_text("[historical](gone.md)\n\nUpdated.\n")
                wf.write_bytes(workflow.replace(b"    steps:\n", b"    steps:\n      # policy\n", 1))
                policy = commit()
                self.assertEqual(set(classify(base, policy)), {"AGENTS.md", WORKFLOW})
                check_document(policy, "AGENTS.md", base)
                wf.write_bytes(workflow + b"      - run: echo updated\n")
                self.assertIsNone(classify(policy, commit()))
                wf.write_bytes(workflow)
                Path("app.py").write_text("compute()\n")
                earlier = commit()
                doc.write_text("[new](missing.md)\n")
                tip = commit()
                tree = git("rev-parse", "HEAD^{tree}").decode().strip()
                merge = git("commit-tree", tree, "-p", base, "-p", tip, "-m", "merge").decode().strip()
                event = {"pull_request": {"base": {"sha": base}, "head": {"sha": tip}}}
                self.assertEqual(candidate(event, "pull_request", merge), base)
                self.assertIsNone(classify(base, merge))
                self.assertEqual(classify(earlier, tip), ["AGENTS.md"])
                with self.assertRaises(ValueError):
                    check_document(merge, "AGENTS.md", base)
                for action in ("workflow_dispatch", "workflow_call", "push"):
                    self.assertIsNone(candidate(event, action, merge))
                event["pull_request"]["base"]["sha"] = earlier
                self.assertIsNone(candidate(event, "pull_request", merge))
            finally:
                os.chdir(original)

    def test_candidate_tree(self):
        original = Path.cwd()
        with tempfile.TemporaryDirectory() as tmp:
            try:
                os.chdir(tmp)
                git("init", "-q")
                def commit():
                    git("add", "-A")
                    git("-c", "user.name=CI", "-c", "user.email=ci@example.invalid",
                        "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
                    return git("rev-parse", "HEAD").decode().strip()

                Path("app.py").write_text("a\n")
                base = commit()
                Path("AGENTS.md").write_text("[app](app.py)\n")
                doc = commit()
                self.assertEqual(classify(base, doc), ["AGENTS.md"])
                check_document(doc, "AGENTS.md")
                for missing in [None, "0" * 40, "f" * 40, doc]:
                    self.assertIsNone(classify(missing, doc))
                Path("app.py").write_text("b\n")
                code = commit()
                Path("AGENTS.md").write_text("[bad](gone.md)\n")
                mixed = commit()
                self.assertIsNone(classify(doc, mixed))
                self.assertEqual(classify(code, mixed), ["AGENTS.md"])
                with self.assertRaises(ValueError):
                    check_document(mixed, "AGENTS.md")
                Path("AGENTS.md").rename("BUILD.md")
                renamed = commit()
                self.assertIsNone(classify(mixed, renamed))
                Path("BUILD.md").unlink()
                deleted = commit()
                self.assertIsNone(classify(renamed, deleted))
                Path("AGENTS.md").symlink_to("app.py")
                self.assertIsNone(classify(deleted, commit()))
            finally:
                os.chdir(original)


if __name__ == "__main__":
    unittest.main()
