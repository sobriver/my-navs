"""Sent over SSH to python3 -I - with source, executable and mode set on stdin."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import zipfile

# Only portable settings and credentials. Do not sweep a whole profile, its
# platform state, plugin-data, memory providers or the linked skill trees.
FILES = {
    "config.yaml", ".env", ".op.env", "auth.json", "SOUL.md", "profile.yaml",
    "AGENTS.md", "active_profile", "webhook_subscriptions.json", "shell-hooks-allowlist.json",
    "auth/google_oauth.json", ".anthropic_oauth.json", "google_token.json",
    "google_client_secret.json", "google_chat_user_client_secret.json",
    "google_chat_user_token.json", "slack_tokens.json", "feishu_comment_pairing.json",
    "honcho.json", "mem0.json", "cron/jobs.json",
}
CODE_TREES = {"plugins", "scripts", "hooks"}
TREES = CODE_TREES | {"mcp-tokens", "vault", "google_chat_user_tokens",
                      "weixin/accounts", "platforms/weixin/accounts", "pairing",
                      "platforms/pairing", "whatsapp/session", "platforms/whatsapp/session"}
SKIP = {".git", "__pycache__", ".venv", "venv", "node_modules", "logs", "cache",
        "data", "runtime", "sessions", "memories", "skills", "plugin-data", "output",
        "backups", "state-snapshots", ".cache"}
CODE = {".py", ".sh", ".js", ".mjs", ".cjs", ".ts", ".tsx", ".jsx", ".css",
        ".html", ".toml", ".yaml", ".yml", ".jinja", ".j2", ".md", ".svg"}
MANIFESTS = {"package.json", "package-lock.json", "requirements.txt", "plugin.json",
             "config.json", "settings.json", ".env", "manifest.json", ".installed.json",
             ".install-metadata.json", ".hermes-catalog.json"}


def selected(base):
    for name in FILES:
        file = base / name
        if file.parent.is_symlink() or file.is_symlink():
            raise ValueError("linked configuration")
        if file.exists():
            yield file
    for tree in TREES:
        root = base / tree
        if root.is_symlink() or root.parent.is_symlink():
            raise ValueError("linked configuration tree")
        if not root.exists():
            continue
        for directory, dirs, names in os.walk(root, onerror=raise_error):
            dirs[:] = [d for d in dirs if d not in SKIP]
            folder = Path(directory)
            if any((folder / d).is_symlink() for d in dirs):
                raise ValueError("linked directory")
            for name in names:
                file = folder / name
                if tree.endswith("pairing"):
                    if not name.endswith("-approved.json"):
                        continue
                elif tree in CODE_TREES:
                    if file.suffix not in CODE and name not in MANIFESTS:
                        continue
                elif file.suffix not in {".json", ".enc", ".key", ".pem"}:
                    continue
                yield file


def raise_error(error):
    raise error


def jobs_only(file):
    doc = json.loads(file.read_text(encoding="utf-8-sig"))
    jobs = doc if isinstance(doc, list) else doc["jobs"]
    for job in jobs:
        # Keep scheduling anchors and counters so a finished job isn't rearmed.
        for key in list(job):
            if (key.startswith(("last_", "claim_", "running_")) and key != "last_run_at") or key in {
                "history", "output", "result", "error", "claim", "runs", "executions"
            }:
                del job[key]
    return json.dumps(doc, ensure_ascii=False).encode()


def digest(stream):
    h = hashlib.sha256()
    for chunk in iter(lambda: stream.read(256 * 1024), b""):
        h.update(chunk)
    return h.hexdigest()


def stage(home, dest, report):
    profiles = home / "profiles"
    bases = [home]
    if profiles.is_symlink():
        raise ValueError("linked profiles")
    if profiles.exists():
        for profile in profiles.iterdir():
            if profile.name.startswith("."):
                continue
            if profile.is_symlink():
                raise ValueError("linked profile")
            if profile.is_dir():
                bases.append(profile)
    expected = {}
    report["Profiles"] = len(bases) - 1
    report["NoCredentials"] = True
    for base in bases:
        for file in selected(base):
            rel = file.relative_to(home)
            if file.is_symlink() or not file.is_file() or file.resolve() != file or "\\" in rel.as_posix():
                raise ValueError("unsafe file")
            target = dest / rel
            target.parent.mkdir(parents=True, exist_ok=True)
            if file.relative_to(base).as_posix() == "cron/jobs.json":
                target.write_bytes(jobs_only(file))
                report["External"] = True
            else:
                shutil.copyfile(file, target)
            if file.name == "config.yaml":
                if re.search(rb"mcp_servers|command:|cwd:|https?://|localhost|127\.0\.0\.1", target.read_bytes()):
                    report["External"] = True
            if file.relative_to(base).parts[0] == "plugins":
                report["Plugins"] = True
            if file.parent == home and file.name in (".env", "auth.json") and target.stat().st_size:
                report["NoCredentials"] = False
            with target.open("rb") as f:
                expected[rel.as_posix()] = digest(f)
    if "config.yaml" not in expected:
        raise ValueError("missing config")
    return expected


def verify(archive, expected):
    # Some CLI versions create lock files, default skills or caches at startup.
    # Keep the original ZIP when possible. Never publish unrequested entries.
    with zipfile.ZipFile(archive) as z:
        if len(set(z.namelist())) != len(z.namelist()):
            raise ValueError("duplicate entry")
        for name, checksum in expected.items():
            with z.open(name) as f:
                if digest(f) != checksum:
                    raise ValueError("modified configuration")
        if set(z.namelist()) == set(expected):
            return archive
        clean = archive.with_name("selected.zip")
        with zipfile.ZipFile(clean, "w", compression=zipfile.ZIP_DEFLATED) as out:
            for name in expected:
                with z.open(name) as src, out.open(name, "w") as dst:
                    shutil.copyfileobj(src, dst)
    with zipfile.ZipFile(clean) as z:
        if z.testzip() is not None:
            raise ValueError("archive CRC")
    return clean


def cli_version(cmd, env, temp):
    # Cosmetic only. Older launchers can reject --version or print it to stderr.
    try:
        result = subprocess.run([cmd, "--version"], env=env, cwd=temp, timeout=5,
                                stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    except (OSError, subprocess.TimeoutExpired):
        return ""
    match = re.search(rb"\d+\.\d+(?:\.\d+)?", result.stdout) if result.returncode == 0 else None
    return match.group().decode() if match else ""


def run(temp):
    global phase
    phase = "home"
    home = Path(source or os.environ.get("HERMES_HOME") or Path.home() / ".hermes").expanduser().resolve()
    if not (home / "config.yaml").is_file():
        raise FileNotFoundError()
    phase = "cli"
    # Preserve the account's HOME for user-installed launchers and Python tools.
    # Only the Hermes data root is redirected to the staged configuration.
    local_bin = Path.home() / ".local/bin"
    candidates = [executable] if executable else [
        shutil.which("hermes"), local_bin / "hermes", home / "bin/hermes",
        home / "hermes-agent/.hermes/bin/hermes", home / "hermes-agent/venv/bin/hermes",
        home / "hermes-agent/.venv/bin/hermes",
    ]
    cmd = next(str(p) for p in candidates if p and Path(p).is_absolute()
               and Path(p).is_file() and os.access(p, os.X_OK))
    dest = temp / ".hermes"
    dest.mkdir()
    env = dict(os.environ, HERMES_HOME=str(dest), NO_COLOR="1")
    env["PATH"] = os.pathsep.join([env.get("PATH") or os.defpath, str(local_bin)])
    env.pop("HERMES_PROFILE", None)
    report = {"Home": str(home), "Command": cmd}
    phase = "stage"
    expected = stage(home, dest, report)
    phase = "backup"
    archive = temp / "backup.zip"
    try:
        subprocess.run([cmd, "backup", "-o", str(archive)], env=env, cwd=temp, check=True,
                       stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=600)
    except (FileNotFoundError, PermissionError, subprocess.TimeoutExpired, subprocess.CalledProcessError) as exc:
        # Never relay CLI output: it can contain credentials or configuration.
        report["Error"] = {FileNotFoundError: "interpreter", PermissionError: "permission",
                           subprocess.TimeoutExpired: "timeout"}.get(type(exc), "backup")
        if isinstance(exc, subprocess.CalledProcessError):
            report["ExitCode"] = exc.returncode
        print(json.dumps(report), flush=True)
        sys.exit(1)
    phase = "zip"
    archive = verify(archive, expected)
    if mode == "test":
        report["Version"] = cli_version(cmd, env, temp)
    with archive.open("rb") as f:
        report["Size"] = archive.stat().st_size
        report["SHA256"] = digest(f)
        f.seek(0)
        print(json.dumps(report), flush=True)
        shutil.copyfileobj(f, sys.stdout.buffer)
        sys.stdout.buffer.flush()


def terminate(*_):
    raise SystemExit(1)


if __name__ == "__main__":
    os.umask(0o077)
    signal.signal(signal.SIGTERM, terminate)
    if hasattr(signal, "SIGHUP"):
        signal.signal(signal.SIGHUP, terminate)
    phase = "stage"
    try:
        with tempfile.TemporaryDirectory(prefix="my-navs-hermes-") as workspace:
            run(Path(workspace))
    except Exception:
        print(json.dumps({"Error": phase}), flush=True)
        sys.exit(1)
