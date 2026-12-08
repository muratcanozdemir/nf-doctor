"""Tests of bump.py, on a copy of the repository's own package files."""

import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

import bump

REPO = pathlib.Path(__file__).resolve().parent.parent
SHA = "ab" * 32


class BumpTest(unittest.TestCase):
    def setUp(self):
        self.root = pathlib.Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.root)
        for path in [bump.SPACK, bump.INSTALL_DOC]:
            (self.root / path).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(REPO / path, self.root / path)
        (self.root / bump.EASYBUILD).mkdir(parents=True)
        for ec in (REPO / bump.EASYBUILD).glob("nf-doctor-*.eb"):
            shutil.copy(ec, self.root / bump.EASYBUILD)
        self.old_ec = next((self.root / bump.EASYBUILD).glob("*.eb")).name

    def run_bump(self, version="9.8.7", sha=SHA):
        return subprocess.run(
            [sys.executable, "-I", str(REPO / "packaging/bump.py"), "--root", str(self.root),
             "--version", version, "--sha256", sha],
            capture_output=True, text=True)

    def test_bump(self):
        r = self.run_bump()
        self.assertEqual(r.returncode, 0, r.stderr)
        spack = (self.root / bump.SPACK).read_text()
        versions = [l.strip() for l in spack.splitlines() if l.strip().startswith("version(")]
        # The new version first; the earlier ones kept.
        self.assertEqual(versions[0], f'version("9.8.7", sha256="{SHA}")')
        self.assertGreater(len(versions), 1)
        self.assertIn("/archive/refs/tags/v9.8.7.tar.gz", spack)

        configs = [p.name for p in (self.root / bump.EASYBUILD).glob("*.eb")]
        self.assertEqual(configs, ["nf-doctor-9.8.7.eb"])
        ec = (self.root / bump.EASYBUILD / "nf-doctor-9.8.7.eb").read_text()
        self.assertIn("version = '9.8.7'\n", ec)
        self.assertIn(f"checksums = ['{SHA}']\n", ec)
        doc = (self.root / bump.INSTALL_DOC).read_text()
        self.assertIn("nf-doctor-9.8.7.eb", doc)
        self.assertNotIn(self.old_ec, doc)

    def test_again_changes_nothing(self):
        self.assertEqual(self.run_bump().returncode, 0)
        before = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        self.assertEqual(self.run_bump().returncode, 0)
        after = {p: p.read_bytes() for p in self.root.rglob("*") if p.is_file()}
        self.assertEqual(before, after)

    def test_bad_arguments(self):
        for version, sha in [("v1.0.0", SHA), ("1.0", SHA), ("1.0.0", "abc"), ("1.0.0", SHA.upper())]:
            r = self.run_bump(version, sha)
            self.assertEqual(r.returncode, 2, (version, sha))
        # Nothing was changed.
        self.assertTrue((self.root / bump.EASYBUILD / self.old_ec).exists())

    def test_easyconfig_without_checksum(self):
        with self.assertRaises(ValueError):
            bump.bump_easybuild("version = '1.0.0'\n", "2.0.0", SHA)


if __name__ == "__main__":
    unittest.main()
