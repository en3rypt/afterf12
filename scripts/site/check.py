"""Offline release checks for the single-page AfterF12 site."""

import json
import re
import stat
import struct
import sys
import xml.etree.ElementTree as ET
from html.parser import HTMLParser
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MANIFEST = Path(__file__).with_name("files.json")
MAX_FILE = 1024 * 1024
MAX_TOTAL = 4 * MAX_FILE
RELEASE_PATH = re.compile(r"(?:[a-z0-9][a-z0-9_-]*/)*[a-z0-9][a-z0-9_-]*\.(html|css|js|png|svg)")
OWNER = "https://github.com/en3rypt"
REPO = OWNER + "/afterf12"
TAP = OWNER + "/homebrew-tap"
BRAND = ROOT / "internal/brand/brand.go"
VERSION = re.search(r'^\s*Version\s*=\s*"([0-9]+\.[0-9]+\.[0-9]+)"$', BRAND.read_text(), re.M)[1]
DMG = f"{REPO}/releases/download/v{VERSION}/AfterF12-{VERSION}-arm64.dmg"
PUBLIC_LINKS = {
    OWNER, REPO, REPO + "/blob/main/LICENSE", TAP, DMG, DMG + ".sha256",
    TAP + "/blob/main/Casks/afterf12.rb",
    f"{REPO}/releases/tag/v{VERSION}",
}


def inventory(site, entries):
    """Check each directory before descending, including the release root."""
    if not isinstance(entries, list):
        raise ValueError("The release manifest must be a list")
    allowed = set()
    for name in entries:
        if not isinstance(name, str) or not RELEASE_PATH.fullmatch(name):
            raise ValueError(f"Invalid release path: {name!r}")
        if name in allowed:
            raise ValueError(f"Duplicate release path: {name}")
        allowed.add(name)

    directories = {parent for name in allowed for parent in Path(name).parents}
    pending = [site]
    found = set()
    total = 0
    while pending:
        path = pending.pop()
        relative = path.relative_to(site)
        info = path.lstat()
        if stat.S_ISLNK(info.st_mode):
            raise ValueError(f"Symlink in release: {relative}")
        if stat.S_ISDIR(info.st_mode) and relative in directories:
            pending.extend(path.iterdir())
            continue
        if not stat.S_ISREG(info.st_mode) or relative.as_posix() not in allowed:
            raise ValueError(f"Unexpected release entry: {relative}")
        total += info.st_size
        if not 0 < info.st_size <= MAX_FILE or total > MAX_TOTAL:
            raise ValueError(f"Release size limit or empty file: {relative}")
        found.add(relative.as_posix())
    if allowed != found:
        raise ValueError(f"Missing release files: {sorted(allowed - found)}")
    return found


def image_size(path):
    if path.suffix == ".svg":
        svg = ET.parse(path).getroot()
        if svg.tag != "{http://www.w3.org/2000/svg}svg":
            raise ValueError(f"Not an SVG: {path.name}")
        return svg.get("width"), svg.get("height")
    data = path.read_bytes()
    if (not data.startswith(b"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
            or not data.endswith(b"\x00\x00\x00\x00IEND\xaeB`\x82")):
        raise ValueError(f"Invalid PNG header or trailer: {path.name}")
    width, height = struct.unpack_from(">II", data, 16)
    return str(width), str(height)


def check_link(link, ids):
    target, _, fragment = link.partition("#")
    if (not target and fragment in ids) or link in PUBLIC_LINKS:
        return
    raise ValueError(f"Broken or unapproved link: {link!r}")


class Page(HTMLParser):
    def __init__(self):
        super().__init__()
        self.ids = set()
        self.links = []
        self.assets = set()
        self.images = {}

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if "id" in attrs:
            name = attrs["id"]
            if not name or name in self.ids:
                raise ValueError(f"Empty or duplicate ID: {name!r}")
            self.ids.add(name)
        if tag in ("a", "use"):
            self.links.append(attrs.get("href") or "")
        if tag in ("base", "iframe") or "srcset" in attrs:
            raise ValueError(f"Unsupported asset source on <{tag}>")
        if tag == "script" and (attrs.get("src") != "demo.js" or "defer" not in attrs):
            raise ValueError("Only the deferred demo.js script is expected")
        if tag == "link":
            self.assets.add(attrs.get("href") or "")
        if tag in ("script", "img") or "src" in attrs:
            self.assets.add(attrs.get("src") or "")
        if tag == "img":
            src = attrs.get("src")
            if not attrs.get("alt"):
                raise ValueError(f"Missing image description: {src}")
            self.images.setdefault(src, set()).add((attrs.get("width"), attrs.get("height")))


def check(site):
    files = inventory(site, json.loads(MANIFEST.read_text(encoding="utf-8")))
    required = {"index.html", "style.css", "demo.js"}
    if not required <= files:
        raise ValueError(f"Missing manifest entries: {sorted(required - files)}")
    page = Page()
    page.feed((site / "index.html").read_text(encoding="utf-8"))
    page.close()
    for link in page.links:
        check_link(link, page.ids)
    if not {DMG, DMG + ".sha256"} <= set(page.links):
        raise ValueError("Missing public DMG or checksum link")
    if page.links.count(DMG) != 2 or f"{REPO}/releases/tag/v{VERSION}" not in page.links:
        raise ValueError("Both download buttons and release notes must match the app version")
    css = (site / "style.css").read_text(encoding="utf-8")
    if re.search(r"@import\b|url\s*\(", css, re.I):
        raise ValueError("Keep all site asset references in index.html, not CSS")
    expected = files - {"index.html"}
    if page.assets != expected:
        raise ValueError(f"Unknown or unused assets: {sorted(page.assets ^ expected)}")
    for name in files:
        if name.endswith((".png", ".svg")):
            size = image_size(site / name)
            if name in page.images and page.images[name] != {size}:
                raise ValueError(f"Incorrect image dimensions: {name}, expected {size}")


if __name__ == "__main__":
    try:
        check(ROOT / "site")
    except (OSError, ValueError, ET.ParseError) as error:
        sys.exit(f"Site check failed: {error}")
    print("Site inventory, links and assets passed.")
