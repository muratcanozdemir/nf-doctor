#!/usr/bin/env python3
"""Build a Python wheel that installs the nf-doctor binary.

The binary goes in nf_doctor-VERSION.data/scripts/, which pip and uv install
into the environment's bin directory, as maturin does for binary-only
packages. The wheel holds no Python code. The binary is static (CGO is off),
so the wheel is tagged for both glibc (manylinux) and musl (musllinux).

    build.py --binary dist/.../nf-doctor --arch amd64 --version 0.1.0 --out dist/

Standard library only. Output is reproducible: entries are sorted and dated
SOURCE_DATE_EPOCH, or 1980-01-01 when that is not set.
"""

import argparse
import base64
import hashlib
import os
import pathlib
import re
import time
import zipfile

NAME = "nf-doctor"
DIST = "nf_doctor"
ARCHES = {"amd64": "x86_64", "arm64": "aarch64"}
SUMMARY = "Checks a Slurm site before a Nextflow run, and explains failures after one."
URL = "https://github.com/muratcanozdemir/nf-doctor"
DOCS = "https://muratcanozdemir.github.io/nf-doctor/"
# A version as PEP 440 accepts it, in the plain form releases use.
VERSION = re.compile(r"^\d+(\.\d+)*((a|b|rc)\d+)?(\.post\d+)?(\.dev\d+)?$")


def tags(arch):
    machine = ARCHES[arch]
    return [f"py3-none-{plat}_{machine}" for plat in ("manylinux_2_17", "manylinux2014", "musllinux_1_1")]


def wheel_name(version, arch):
    # One file, every tag: a compressed tag set joins platforms with dots.
    platforms = ".".join(t.split("-", 2)[2] for t in tags(arch))
    return f"{DIST}-{version}-py3-none-{platforms}.whl"


def digest(data):
    return "sha256=" + base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=").decode()


def build(binary, arch, version, readme, license_text, out):
    if arch not in ARCHES:
        raise SystemExit(f"unknown arch {arch!r}; one of {sorted(ARCHES)}")
    if not VERSION.match(version):
        raise SystemExit(f"{version!r} is not a release version (PEP 440), such as 0.1.0")
    info = f"{DIST}-{version}.dist-info"
    metadata = "\n".join([
        "Metadata-Version: 2.4",
        f"Name: {NAME}",
        f"Version: {version}",
        f"Summary: {SUMMARY}",
        "License-Expression: MIT",
        "License-File: LICENSE",
        f"Project-URL: Homepage, {URL}",
        f"Project-URL: Documentation, {DOCS}",
        "Classifier: Environment :: Console",
        "Classifier: Operating System :: POSIX :: Linux",
        "Classifier: Topic :: Scientific/Engineering :: Bio-Informatics",
        "Description-Content-Type: text/markdown",
        "",
        readme,
    ])
    wheel = "\n".join(["Wheel-Version: 1.0", "Generator: nf-doctor packaging/wheel/build.py",
                       "Root-Is-Purelib: false"] + [f"Tag: {t}" for t in tags(arch)]) + "\n"
    files = [
        (f"{DIST}-{version}.data/scripts/{NAME}", binary, 0o755),
        (f"{info}/METADATA", metadata.encode(), 0o644),
        (f"{info}/WHEEL", wheel.encode(), 0o644),
        (f"{info}/licenses/LICENSE", license_text.encode(), 0o644),
    ]
    record = "".join(f"{name},{digest(data)},{len(data)}\n" for name, data, _ in files) + f"{info}/RECORD,,\n"
    files.append((f"{info}/RECORD", record.encode(), 0o644))

    epoch = int(os.environ.get("SOURCE_DATE_EPOCH", "315532800"))
    date = time.gmtime(max(epoch, 315532800))[:6]
    path = out / wheel_name(version, arch)
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        # RECORD last, as the wheel format asks.
        for name, data, mode in files:
            entry = zipfile.ZipInfo(name, date_time=date)
            entry.external_attr = (0o100000 | mode) << 16
            entry.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(entry, data)
    return path


def main():
    p = argparse.ArgumentParser(description="Build a Python wheel that installs the nf-doctor binary.")
    p.add_argument("--binary", required=True, type=pathlib.Path)
    p.add_argument("--arch", required=True, choices=sorted(ARCHES))
    p.add_argument("--version", required=True, help="PEP 440 release version, without a leading v")
    p.add_argument("--root", type=pathlib.Path, default=pathlib.Path(__file__).resolve().parents[2],
                   help="repository root, for README.md and LICENSE")
    p.add_argument("--out", required=True, type=pathlib.Path)
    a = p.parse_args()
    a.out.mkdir(parents=True, exist_ok=True)
    path = build(a.binary.read_bytes(), a.arch, a.version.removeprefix("v"),
                 (a.root / "README.md").read_text(), (a.root / "LICENSE").read_text(), a.out)
    print(path)


if __name__ == "__main__":
    main()
