"""Prepare a version locally, or verify and promote one tested Mac preview in CI."""

import argparse
import base64
import hashlib
import json
import os
import re
import subprocess
import tempfile
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REPO = "en3rypt/afterf12"
TAP_REPO = "en3rypt/homebrew-tap"
TAP = f"repos/{TAP_REPO}/contents/Casks/afterf12.rb"
BRAND = ROOT / "internal/brand/brand.go"
INDEX = ROOT / "site/index.html"
TEMPLATE = ROOT / "packaging/afterf12.rb.in"
VERSION = re.search(r'^\s*Version\s*=\s*"([^"]+)"$', BRAND.read_text(), re.M)[1]
TAG = f"v{VERSION}"
IMAGE = f"AfterF12-{VERSION}-arm64.dmg"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def version(value):
    require(re.fullmatch(r"(?:0|[1-9][0-9]*)(?:\.(?:0|[1-9][0-9]*)){2}", value),
            "Expected a numeric major.minor.patch version without leading zeroes")
    return tuple(map(int, value.split(".")))


def prepare(new):
    require(version(new) > version(VERSION), "Choose a higher version")
    html = INDEX.read_text()
    require(f"/releases/tag/{TAG}" in html and html.count(IMAGE) == 3,
            "Check the current website release links before bumping")
    html = html.replace(TAG, f"v{new}").replace(IMAGE, f"AfterF12-{new}-arm64.dmg")
    brand = BRAND.read_text().replace(f'"{VERSION}"', f'"{new}"', 1)
    BRAND.write_text(brand)
    INDEX.write_text(html)
    print(f"Review and commit {BRAND.name} and {INDEX.name} before tagging v{new}.")


def gh(*args):
    return subprocess.check_output(["gh", *args], text=True).strip()


def check_ref():
    require(os.environ["GITHUB_REPOSITORY"] == REPO and
            os.environ["GITHUB_EVENT_NAME"] == "push" and
            os.environ["GITHUB_REF"] == f"refs/tags/{TAG}", "Tag must match the app version")
    for ref in ("heads/main", f"tags/{TAG}"):
        sha = gh("api", f"repos/{REPO}/commits/refs/{ref}", "--jq", ".sha")
        require(sha == os.environ["GITHUB_SHA"], f"{ref} no longer points to this commit")


def cask(digest):
    return (TEMPLATE.read_text().replace("@VERSION@", VERSION)
            .replace("@SHA256@", digest).replace("@BUNDLE_ID@", "com.en3rypt.afterf12"))


def verify(directory):
    image = directory / IMAGE
    require(image.is_file() and image.stat().st_size > 0, "Missing disk image")
    digest = hashlib.sha256(image.read_bytes()).hexdigest()
    require((directory / f"{IMAGE}.sha256").read_bytes() == f"{digest}  {IMAGE}\n".encode(),
            "DMG checksum or filename mismatch")
    require((directory / "Casks/afterf12.rb").read_text() == cask(digest),
            "Cask does not match the reviewed template and DMG")
    return digest


def merge_cask(blob_sha, digest):
    # Start from a fresh ref; do not merge a contributor's existing branch or PR.
    repo = f"repos/{TAP_REPO}"
    base = gh("api", f"{repo}/git/ref/heads/main", "--jq", ".object.sha")
    branch = f"release/afterf12-{VERSION}-{uuid.uuid4().hex[:12]}"
    title = f"Update AfterF12 to {VERSION}"
    gh("api", "--method", "POST", f"{repo}/git/refs",
       "-f", f"ref=refs/heads/{branch}", "-f", f"sha={base}")
    change = json.loads(gh("api", "--method", "PUT", TAP, "-f", f"branch={branch}",
                           "-f", f"sha={blob_sha}", "-f", f"message={title}",
                           "-f", "content=" + base64.b64encode(cask(digest).encode()).decode()))
    commit = change["commit"]
    require([parent["sha"] for parent in commit["parents"]] == [base], "Tap branch changed")
    pr = json.loads(gh("api", "--method", "POST", f"{repo}/pulls", "-f", f"title={title}",
                       "-f", f"head={branch}", "-f", "base=main",
                       "-f", f"body=https://github.com/{REPO}/releases/tag/{TAG}\n\nSHA-256: `{digest}`"))
    require(pr["base"]["sha"] == base and pr["head"]["sha"] == commit["sha"],
            "Tap PR changed; inspect the pull request before retrying")
    print(pr["html_url"])
    gh("pr", "merge", str(pr["number"]), "--repo", TAP_REPO, "--squash",
       "--match-head-commit", commit["sha"], "--delete-branch")


def tap(digest, write):
    remote = json.loads(gh("api", TAP))
    old = base64.b64decode(remote["content"]).decode()
    if old == cask(digest):
        return
    match = re.search(r'^  version "([^"]+)"$', old, re.M)
    require(match and version(match[1]) < version(VERSION), "Refusing to replace or downgrade the cask")
    if write:
        merge_cask(remote["sha"], digest)
        require(gh("api", TAP, "--jq", ".content | @base64d") == cask(digest).strip(),
                "Published cask verification failed")


def publish(directory, digest):
    check_ref()
    # A retry may finish a partial rollout, but must never overwrite a public binary.
    releases = gh("api", "--paginate", f"repos/{REPO}/releases?per_page=100",
                  "--jq", ".[] | select(.draft == false) | .tag_name").splitlines()
    for tag in releases:
        if re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
            require(version(tag[1:]) <= version(VERSION), "A newer release already exists")
    if TAG not in releases:
        notes = ("Apple silicon · macOS 13+. Open the DMG and drag AfterF12 to Applications. "
                 "[Homebrew and setup](https://afterf12.en3rypt.com/#setup)\n\n"
                 "This preview is ad-hoc signed, not notarized by Apple. macOS may block it. "
                 "Keep Gatekeeper enabled. Only pair on trusted networks; default Wi-Fi uses "
                 "unencrypted HTTP. Use HTTPS for sensitive work.\n\n"
                 f"SHA-256: `{digest}`")
        gh("release", "create", TAG, "--repo", REPO, "--verify-tag", "--prerelease",
           "--title", f"AfterF12 {VERSION} — Mac preview", "--generate-notes", "--notes", notes,
           str(directory / IMAGE), str(directory / f"{IMAGE}.sha256"), str(ROOT / "LICENSE"))
    with tempfile.TemporaryDirectory() as folder:
        for source in (directory / IMAGE, directory / f"{IMAGE}.sha256", ROOT / "LICENSE"):
            gh("release", "download", TAG, "--repo", REPO, "--pattern", source.name, "--dir", folder)
            require((Path(folder) / source.name).read_bytes() == source.read_bytes(),
                    f"Published {source.name} differs; stop and inspect the original release")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["prepare", "version", "guard", "verify",
                                            "check-tap", "publish", "update-tap"])
    parser.add_argument("new_version", nargs="?")
    args = parser.parse_args()
    version(VERSION)
    if args.command == "prepare":
        prepare(args.new_version or "")
    elif args.command == "version":
        print(VERSION)
    elif args.command == "guard":
        check_ref()
    else:
        directory = ROOT / "build/dist" / VERSION
        digest = verify(directory)
        if args.command == "publish":
            publish(directory, digest)
        elif args.command in ("check-tap", "update-tap"):
            tap(digest, args.command == "update-tap")
        print(f"{IMAGE}: {digest}")


if __name__ == "__main__":
    main()
