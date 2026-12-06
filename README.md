# nf-doctor

Checks a Slurm site before a Nextflow run, and explains failures after one.
Early prototype, not yet used on a production site.

**Documentation: <https://muratcanozdemir.github.io/nf-doctor/>**

```sh
go install github.com/muratcanozdemir/nf-doctor/cmd/nf-doctor@latest
nf-doctor preflight -work /shared/me/work -pipeline main.nf
nf-doctor explain
nf-doctor usage .nextflow.log*       # what your runs used; admins: usage -site
```

Exit status: 0 nothing wrong, 1 problems found, 2 could not check.

- [Install](docs/install.md)
- [preflight](docs/preflight.md), [explain](docs/explain.md) and [usage](docs/usage.md)
- [Diagnoses and how each is tested](docs/diagnoses.md)
- [Examples](docs/examples.md)
- [Limitations](docs/limitations.md)
- [Development](docs/development.md)

## License

[MIT](LICENSE)
