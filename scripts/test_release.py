import base64
import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import release as r


class ReleaseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dist = Path(tmp.name)
        (self.dist / "Casks").mkdir()
        self.image = self.dist / r.IMAGE
        self.image.write_bytes(b"sample disk image")
        self.digest = hashlib.sha256(self.image.read_bytes()).hexdigest()
        self.checksum = self.dist / (r.IMAGE + ".sha256")
        self.checksum.write_text(f"{self.digest}  {r.IMAGE}\n")
        self.cask = self.dist / "Casks/afterf12.rb"
        self.cask.write_text(r.cask(self.digest))

    def test_prepare(self):
        brand, index = self.dist / "brand.go", self.dist / "index.html"
        brand.write_text(r.BRAND.read_text())
        index.write_text(r.INDEX.read_text())
        new = f"{r.version(r.VERSION)[0]+1}.0.0"
        with patch.multiple(r, BRAND=brand, INDEX=index):
            for bad in ("01.2.3", "1.2", "1.2.3-beta", "1.2.3\n", r.VERSION, "0.0.0"):
                with self.assertRaises(ValueError):
                    r.prepare(bad)
            r.prepare(new)
        self.assertIn(f'"{new}"', brand.read_text())
        self.assertEqual(index.read_text().count(f"AfterF12-{new}-arm64.dmg"), 3)
        self.assertNotIn(r.TAG, index.read_text())

    @patch.dict(os.environ, GITHUB_EVENT_NAME="push", GITHUB_REPOSITORY=r.REPO,
                GITHUB_REF=f"refs/tags/{r.TAG}", GITHUB_SHA="reviewed")
    @patch("release.gh")
    def test_tag_and_branch_must_match(self, gh):
        gh.return_value = "reviewed"
        r.check_ref()
        for ref in ("refs/heads/main", "refs/tags/v1.2.3-rc", f"refs/tags/{r.TAG}/extra"):
            with patch.dict(os.environ, GITHUB_REF=ref), self.assertRaises(ValueError):
                r.check_ref()
        for commits in (["other"], ["reviewed", "other"]):
            gh.side_effect = commits
            with self.assertRaises(ValueError):
                r.check_ref()

    def test_reject_modified_artifacts(self):
        self.assertEqual(r.verify(self.dist), self.digest)
        for file in (self.image, self.checksum, self.cask):
            original = file.read_bytes()
            file.write_bytes(original + b"changed")
            with self.assertRaises(ValueError):
                r.verify(self.dist)
            file.write_bytes(original)

    @patch("release.gh")
    def test_tap_retry_and_downgrade(self, gh):
        def remote(text):
            return json.dumps({"content": base64.b64encode(text.encode()).decode(), "sha": "old"})

        gh.return_value = remote(self.cask.read_text())
        r.tap(self.digest, True)
        gh.assert_called_once_with("api", r.TAP)
        for changed in (r.cask("0" * 64), '  version "99999.0.0"', "invalid"):
            gh.return_value = remote(changed)
            with self.assertRaises(ValueError):
                r.tap(self.digest, True)
        gh.side_effect = [remote('  version "0.0.0"'), "", self.cask.read_text().strip()]
        r.tap(self.digest, True)
        self.assertIn("sha=old", gh.call_args_list[-2].args)

    @patch("release.check_ref")
    @patch("release.gh")
    def test_published_image_is_never_replaced(self, gh, _guard):
        def existing(*args):
            if args[0] == "api":
                return r.TAG
            self.assertEqual(args[:2], ("release", "download"))
            name = args[args.index("--pattern") + 1]
            (Path(args[-1]) / name).write_bytes(b"other image")

        gh.side_effect = existing
        with self.assertRaisesRegex(ValueError, "differs"):
            r.publish(self.dist, self.digest)


if __name__ == "__main__":
    unittest.main()
