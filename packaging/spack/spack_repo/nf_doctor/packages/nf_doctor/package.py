# A Spack package for nf-doctor, to be offered to spack/spack-packages; CI installs it from
# this repository (spack repo add packaging/spack/spack_repo/nf_doctor).
from spack_repo.builtin.build_systems.go import GoPackage

from spack.package import *


class NfDoctor(GoPackage):
    """Checks a Slurm site before a Nextflow run, and explains failures after one."""

    homepage = "https://muratcanozdemir.github.io/nf-doctor/"
    url = "https://github.com/muratcanozdemir/nf-doctor/archive/refs/tags/v0.4.0.tar.gz"
    git = "https://github.com/muratcanozdemir/nf-doctor.git"

    license("MIT")

    version("0.4.0", sha256="ecb9399041b5d9bf13fb497f609d732846bf0c0d78a6229113283d1d71f67a80")

    version("0.3.0", sha256="9ea26e31e2e5e2707997aaf5975a0ce2de6ac470b5cab9035ff5ce0d64b248eb")

    depends_on("go@1.26:", type="build")

    @property
    def ldflags(self):
        return [f"-X main.version={self.spec.version}"]

    @property
    def build_args(self):
        return ["./cmd/nf-doctor"]

    @property
    def check_args(self):
        return ["./..."]
