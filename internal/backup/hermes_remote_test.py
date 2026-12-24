"""Run with python -B internal/backup/hermes_remote_test.py.

Set HERMES_TEST_CLI to a Hermes executable to also exercise backup and import.
Only synthetic configurations are used. No production SSH or OSS access.
"""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import zipfile

import hermes_remote as remote


class BackupTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name).resolve()
        self.source = self.base / "original"
        self.dest = self.base / "selected"
        self.files = {
            "config.yaml": "model:\n  default: test-model\n",
            ".env": "TEST_FAKE_TOKEN=sample\n",
            "auth.json": '{"providers":{}}',
            "SOUL.md": "sample",
            "platforms/pairing/telegram-approved.json": '{"42":"test"}',
            "weixin/accounts/demo.json": '{"token":"dummy"}',
            "plugins/.install-metadata.json": "{}",
            "mcp-tokens/example.json": "{}",
            "plugins/example/plugin.yaml": "name: example\n",
            "plugins/example/__init__.py": "# fixture",
            "profiles/work/config.yaml": "model:\n  default: test-work\n",
            "profiles/work/.env": "TEST_FAKE_TOKEN=work\n",
            "cron/jobs.json": json.dumps({"jobs": [{"id": "test", "enabled": False,
                "last_status": "error", "last_error": "private", "last_run_at": "2025-01-01T00:00:00Z"}]}),
        }
        self.omit = ["skills/custom/SKILL.md", "profiles/work/state.db", "profiles/work/skills/sub/SKILL.md",
                     "sessions/old.json", "memories/USER.md", "logs/run.log", "state.db", "cache/send.png",
                     "platforms/pairing/telegram-pending.json", "plugins/example/data/log.py",
                     "plugins/example/state.db", "plugin-data/example/saved.json", "cron/output/1.md"]
        for name, text in {**self.files, **dict.fromkeys(self.omit, "private")}.items():
            file = self.source / name
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_bytes(text.encode())

    def test_linked_config_is_rejected(self):
        original = self.source / "config.yaml"
        original.rename(self.base / "linked")
        try:
            original.symlink_to(self.base / "linked")
        except OSError as error:
            self.skipTest(str(error))
        with self.assertRaises(ValueError):
            remote.stage(self.source, self.dest, {})

    def test_selection_and_validation(self):
        report = {}
        expected = remote.stage(self.source, self.dest, report)
        self.assertEqual(set(expected), set(self.files))
        self.assertTrue(report["Plugins"])
        self.assertEqual(report["Profiles"], 1)
        cron = (self.dest / "cron/jobs.json").read_text()
        self.assertNotIn("private", cron)
        self.assertIn("last_run_at", cron)
        archive = self.base / "archive.zip"
        with zipfile.ZipFile(archive, "w") as z:
            for name in expected:
                z.write(self.dest / name, name)
            z.writestr("skills/default/SKILL.md", "unwanted")
            z.writestr("_external/secret", "unwanted")
        with zipfile.ZipFile(remote.verify(archive, expected)) as z:
            self.assertEqual(set(z.namelist()), set(self.files))
        expected["auth.json"] = "invalid"
        with self.assertRaises(ValueError):
            remote.verify(archive, expected)

    @unittest.skipUnless(os.getenv("HERMES_TEST_CLI"), "set HERMES_TEST_CLI for real CLI test")
    def test_official_roundtrip(self):
        cli = str(Path(os.environ["HERMES_TEST_CLI"]).resolve())
        script = Path(remote.__file__).read_text(encoding="utf-8")
        script = "source, executable = " + json.dumps([str(self.source), cli]) + "\n" + script
        env = dict(os.environ, HOME=str(self.base), USERPROFILE=str(self.base),
                   HERMES_HOME=str(self.base / "fresh"), TMPDIR=str(self.base),
                   TEMP=str(self.base), TMP=str(self.base), PYTHONUTF8="1")
        result = subprocess.run([sys.executable, "-I", "-"], input=script.encode(),
                                cwd=self.base, env=env, capture_output=True, timeout=120)
        line, _, content = result.stdout.partition(b"\n")
        self.assertEqual(result.returncode, 0, (line, result.stderr))
        header = json.loads(line)
        self.assertEqual(header["SHA256"], hashlib.sha256(content).hexdigest())
        self.assertEqual(header["Size"], len(content))
        self.assertFalse(list(self.base.glob("my-navs-hermes-*")))
        archive = self.base / "backup.zip"
        archive.write_bytes(content)
        with zipfile.ZipFile(archive) as z:
            self.assertEqual(set(z.namelist()), set(self.files))
        subprocess.run([cli, "import", str(archive), "--force"], cwd=self.base,
                       env=env, timeout=120, check=True)
        target = Path(env["HERMES_HOME"])
        for name,text in self.files.items():
            restored = (target / name).read_bytes()
            if name == "cron/jobs.json":
                self.assertNotIn(b"private", restored)
            else:
                self.assertEqual(restored, text.encode(), name)
        for name in self.omit:
            file = target / name
            self.assertFalse(file.exists() and file.read_bytes() == b"private", name)


if __name__ == "__main__":
    unittest.main()
