"""Prepare a private Linux image context from a pinned, unmodified Hypit checkout."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import zipfile

STUDIO = Path(__file__).resolve().parents[2]
HYPIT = "11ddf34c5a5f20cc17e82e9277fc879d2c371fd3"
SKILL = "16af6d2fe51c3357b54e51d0f59aed98c64c2c0ba9ebf355611008461413bab7"


def original(repo, out):
    tar = out / "hypit.tar"
    subprocess.run(["git", "-C", str(repo), "archive", "--format=tar", "-o", str(tar), HYPIT], check=True)
    skill = out / "hypit.zip"
    with tarfile.open(tar) as arc, zipfile.ZipFile(skill, "w") as archive:
        for item in sorted(arc.getmembers(), key=lambda e: e.name):
            if item.isfile() and item.name.startswith("skills/hypit/"):
                entry = zipfile.ZipInfo(item.name.removeprefix("skills/hypit/"))
                entry.create_system = 3
                entry.external_attr = 0o100644 << 16
                archive.writestr(entry, arc.extractfile(item).read())
    if hashlib.sha256(skill.read_bytes()).hexdigest() != SKILL:
        raise ValueError("Skill does not match the fixed upstream version")


def prepare(repo, out, version):
    runtime = STUDIO / "backend/recreation"
    out.mkdir(parents=True, exist_ok=False)
    original(repo, out)
    # The shared test edge strips /studio. Keep this adjustment in the
    # Studio web container; all other sites continue using their own routes.
    nginx = (STUDIO / "nginx.conf").read_text("utf-8")
    upstream = "proxy_pass http://backend:8080;"
    if not nginx.count(upstream) or nginx.count("proxy_pass ") != nginx.count(upstream):
        raise ValueError("Check Studio proxy locations before preparing the test site")
    nginx = nginx.replace(upstream,
                          "rewrite ^/api(/.*)$ /studio/api$1 break;\n"
                          "        proxy_pass http://ow-suite-studio-backend:8080;")
    (out / "studio-nginx.conf").write_text(nginx, "utf-8", newline="\n")
    backend = STUDIO / "backend"
    shutil.copytree(runtime / "hypit", out / "recreation/hypit", ignore=shutil.ignore_patterns("node_modules", ".hypit"))
    for path in runtime.glob("*.py"):
        if not path.name.startswith("test_"):
            shutil.copyfile(path, out / "recreation" / path.name)
    (out / "pi").mkdir()
    for name in ("package.json", "package-lock.json", "agent-runtime.mjs"):
        shutil.copyfile(backend / "agent-runtime/pi" / name, out / "pi" / name)
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=STUDIO, text=True).strip()
    if subprocess.check_output(["git", "status", "--porcelain", "--", "backend"], cwd=STUDIO):
        commit += "-local"
    flags = f"-s -w -X yingce/backend/internal/buildinfo.Version={version} -X yingce/backend/internal/buildinfo.Commit={commit}"
    for cmd, name in (("server", "yingce-backend"), ("migrate-schema", "migrate-schema")):
        subprocess.run(["go", "build", "-trimpath", "-ldflags", flags, "-o", str(out / name), "./cmd/" + cmd],
                       env=dict(os.environ, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0"), cwd=backend, check=True)
    print(f"Studio {commit} · Hypit {HYPIT} · Skill {SKILL}")


if __name__ == "__main__":
    args = argparse.ArgumentParser()
    args.add_argument("hypit", type=Path)
    args.add_argument("destination", type=Path)
    args.add_argument("--version", required=True)
    options = args.parse_args()
    if not options.version.replace("-", "").replace(".", "").isalnum():
        args.error("use an alphanumeric release identifier with periods or hyphens")
    prepare(options.hypit.resolve(), options.destination.resolve(), options.version)
