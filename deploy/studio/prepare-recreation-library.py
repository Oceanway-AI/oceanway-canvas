"""Export an immutable, verified Studio catalog without unpublished media."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil


def references(value):
    if isinstance(value, dict):
        if "$media" in value:
            yield value["$media"]
        else:
            for entry in value.values():
                yield from references(entry)
    elif isinstance(value, list):
        for entry in value:
            yield from references(entry)


def export(source, root, target):
    catalog = json.loads(source.read_text("utf-8-sig"))
    if catalog["schemaVersion"] != 1:
        raise ValueError("Unsupported catalog schema")
    public = {key: [item for item in catalog[key] if item.get("published") is True]
              for key in ("templates", "styles")}
    refs = sorted(set(references(public)))
    if not refs:
        raise ValueError("No published media")
    target.mkdir(exist_ok=True, parents=True)
    records = {}
    checks = []
    total = 0
    for key in refs:
        item = catalog["media"][key]
        if not re.fullmatch("[a-f0-9]{64}", key) or item["sha256"] != key:
            raise ValueError("Catalog digest mismatch")
        src = (root / item["path"]).resolve(strict=True)
        if not src.is_relative_to(root) or not src.is_file() or src.stat().st_size != item["bytes"]:
            raise ValueError(f"Unverified original: {key}")
        suffix = {"video/mp4": ".mp4", "image/png": ".png", "image/webp": ".webp",
                  "image/jpeg": ".jpg"}[item["mimeType"]]
        relative = f"media/{key[:2]}/{key}{suffix}"
        dest = target / relative
        dest.parent.mkdir(parents=True, exist_ok=True)
        if not dest.exists():
            tmp = dest.with_suffix(".part")
            shutil.copyfile(src, tmp)
            with tmp.open("rb") as file:
                if hashlib.file_digest(file, "sha256").hexdigest() != key:
                    raise ValueError(f"Changed original: {key}")
            tmp.replace(dest)
        else:
            with dest.open("rb") as file:
                if hashlib.file_digest(file, "sha256").hexdigest() != key:
                    raise ValueError(f"Damaged staged item: {key}")
        records[key] = {k: item[k] for k in ("kind", "mimeType", "width", "height",
                                              "durationMs", "hasAudio", "bytes")}
        records[key]["path"] = relative
        checks.append(f"{key}  {relative}\n")
        total += item["bytes"]
    public.update(schemaVersion=1, media=records)
    data = json.dumps(public, ensure_ascii=False, separators=(",", ":"), sort_keys=True).encode()
    digest = hashlib.sha256(data).hexdigest()
    checks.append(f"{digest}  catalog-offline.json\n")
    (target / "catalog-offline.json").write_bytes(data)
    (target / "SHA256SUMS").write_text("".join(checks), "ascii", newline="\n")
    print(f"{len(public['templates'])} templates, {len(public['styles'])} styles, "
          f"{len(refs)} files, {total} bytes. Catalog SHA-256: {digest}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("catalog", type=Path)
    parser.add_argument("library", type=Path)
    parser.add_argument("destination", type=Path)
    args = parser.parse_args()
    export(args.catalog, args.library.resolve(strict=True), args.destination.resolve())
