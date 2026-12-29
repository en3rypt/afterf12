import shutil
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from check import DMG, MAX_FILE, REPO, ROOT, TAP, check, inventory


class SiteTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.site = Path(temp.name) / "site"
        shutil.copytree(ROOT / "site", self.site, symlinks=True)

    def test_invalid_manifest(self):
        for name in ("/index.html", "../index.html", ".hidden.js", "images\\a.png",
                     "images//a.png", "images/./a.png", "config.toml", "demo.js"):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "release path"):
                inventory(self.site, ["demo.js", name])

    def test_unlisted_entries(self):
        for name in (".env", "images/extra.png", "_headers"):
            path = self.site / name
            path.touch()
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "Unexpected"):
                check(self.site)
            path.unlink()
        (self.site / "empty").mkdir()
        with self.assertRaisesRegex(ValueError, "Unexpected"):
            check(self.site)

    def test_symlinks_including_parent_directories(self):
        for path in (self.site, self.site / "images", self.site / "demo.js"):
            target = path.rename(self.site.parent / "original")
            path.symlink_to(target)
            with self.subTest(path=path), self.assertRaisesRegex(ValueError, "Symlink"):
                check(self.site)
            path.unlink()
            target.rename(path)

    def test_missing_empty_or_oversized_file(self):
        path = self.site / "demo.js"
        path.unlink()
        with self.assertRaisesRegex(ValueError, "Missing release files"):
            check(self.site)
        for size in (0, MAX_FILE + 1):
            path.write_bytes(b" " * size)
            with self.subTest(size=size), self.assertRaisesRegex(ValueError, "size limit"):
                check(self.site)

    def test_total_size_limit(self):
        with patch("check.MAX_TOTAL", 1), self.assertRaisesRegex(ValueError, "size limit"):
            check(self.site)

    def test_broken_references(self):
        path = self.site / "index.html"
        original = path.read_text(encoding="utf-8")
        for old, new, error in [
            ('href="#tour"', 'href="#missing"', "link"),
            (DMG, DMG.replace(REPO, TAP), "link"),
            (DMG, DMG.replace("arm64", "intel"), "link"),
            (DMG + ".sha256", TAP, "checksum link"),
            ("https://github.com/", "https://example.org/", "link"),
            ('id="tour"', 'id="main"', "duplicate ID"),
            ('src="demo.js" defer', 'src="demo.js"', "deferred"),
            ("images/layout.png", "images/missing.png", "assets"),
            ('width="', 'width="0', "dimensions"),
            ('alt="AfterF12"', "", "description"),
        ]:
            with self.subTest(old=old):
                self.assertIn(old, original)
                path.write_text(original.replace(old, new, 1), encoding="utf-8")
                with self.assertRaisesRegex(ValueError, error):
                    check(self.site)

    def test_truncated_image(self):
        path = self.site / "images/layout.png"
        path.write_bytes(path.read_bytes()[:32])
        with self.assertRaisesRegex(ValueError, "Invalid PNG"):
            check(self.site)


if __name__ == "__main__":
    unittest.main()
