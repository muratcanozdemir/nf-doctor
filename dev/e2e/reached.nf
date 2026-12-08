// FIRST's stub writes an empty file, which the filter drops: the dry run never
// reaches SECOND, whose image cannot be pulled.
process FIRST { container 'ubuntu:24.04'; output: path 'x.txt'; script: 'echo hi > x.txt'; stub: 'touch x.txt' }
process SECOND { container 'nfd.invalid/none:1'; input: path x; script: 'cat x'; stub: 'true' }
workflow { FIRST() | filter { it.size() > 0 } | SECOND }
