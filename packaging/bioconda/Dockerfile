# The image CI builds the Bioconda recipe in. Pinned by digest; Dependabot updates it.
FROM condaforge/miniforge3:26.9.4-2@sha256:3a0d9b6b5d8b9059aca9b82ee7660b5f558b71fe764b94dea294549e88287bcf
RUN conda install -y -q conda-build && conda clean -y -a
