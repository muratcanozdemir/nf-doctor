"""Raises the Spack package and the EasyBuild easyconfig to a new release.

The release workflow runs it after each release and opens a pull request:

    python3 -I packaging/bump.py --version 0.4.0 --sha256 <sha256 of the tag's tarball>

Spack keeps every version, newest first; EasyBuild has one easyconfig per
version, and this repository keeps only the latest, which CI builds. Running it
again for the same version changes nothing.
"""

import argparse
import pathlib
import re
import sys

SPACK = "packaging/spack/spack_repo/nf_doctor/packages/nf_doctor/package.py"
EASYBUILD = "packaging/easybuild"
INSTALL_DOC = "docs/install.md"


def bump_spack(text, version, sha256):
    if re.search(rf'^\s*version\("{re.escape(version)}"', text, re.M):
        return text
    first = re.search(r'^(\s*)version\(', text, re.M)
    if not first:
        raise ValueError("no version() in the Spack package")
    line = f'{first.group(1)}version("{version}", sha256="{sha256}")\n'
    text = text[: first.start()] + line + text[first.start():]
    return re.sub(r'(/archive/refs/tags/v)[^/"]+(\.tar\.gz")', rf"\g<1>{version}\2", text)


def bump_easybuild(text, version, sha256):
    text, n = re.subn(r"^version = '[^']*'", f"version = '{version}'", text, flags=re.M)
    text, m = re.subn(r"^checksums = \['[0-9a-f]*'\]", f"checksums = ['{sha256}']", text, flags=re.M)
    if n != 1 or m != 1:
        raise ValueError("the easyconfig has no single version and checksums line")
    return text


def main(argv=None):
    p = argparse.ArgumentParser(description="Raises the Spack package and the EasyBuild easyconfig to a new release.")
    p.add_argument("--version", required=True)
    p.add_argument("--sha256", required=True)
    p.add_argument("--root", default=".", help="the repository")
    a = p.parse_args(argv)
    if not re.fullmatch(r"\d+\.\d+\.\d+", a.version):
        p.error(f"--version is X.Y.Z, not {a.version!r}")
    if not re.fullmatch(r"[0-9a-f]{64}", a.sha256):
        p.error("--sha256 is 64 lowercase hex digits")
    root = pathlib.Path(a.root)

    spack = root / SPACK
    spack.write_text(bump_spack(spack.read_text(), a.version, a.sha256))

    configs = sorted((root / EASYBUILD).glob("nf-doctor-*.eb"))
    if len(configs) != 1:
        sys.exit(f"bump.py: expected one easyconfig in {EASYBUILD}, found {len(configs)}")
    old = configs[0]
    new = old.with_name(f"nf-doctor-{a.version}.eb")
    new.write_text(bump_easybuild(old.read_text(), a.version, a.sha256))
    if new != old:
        old.unlink()
        doc = root / INSTALL_DOC
        doc.write_text(doc.read_text().replace(old.name, new.name))


if __name__ == "__main__":
    main()
