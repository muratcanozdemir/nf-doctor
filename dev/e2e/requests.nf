// Processes whose requests the preflight dry run must check. A script that
// runs for real writes REAL-RAN, which the test treats as a failure.
params.outdir = 'results'
params.escalate_mb = 10240
// The eval() output, as nf-core modules report versions, runs a tool that the
// dry run does not have; it must not stop the run.
process FITS     { cpus 2; memory '1 GB'; time '30m'; input: val x
  output: val x; eval('nfd-no-such-tool --version | grep -Eo "[0-9]+(\\.[0-9]+)+"')
  script: 'echo FITS >> REAL-RAN'
  stub: 'true' }
process HUGE     { cpus 64; memory '900 GB'; input: val x
  script: 'echo HUGE >> REAL-RAN'
  stub: 'true' }
process LONGQ    { time '3d'; input: val x
  script: 'echo LONGQ >> REAL-RAN'
  stub: 'true' }
process ESCALATE { memory { (params.escalate_mb as long).MB * task.attempt }; input: val x
  script: 'echo ESCALATE >> REAL-RAN'
  stub: 'true' }
process BADQOS   { clusterOptions '--qos=tiny'; time '2h'; input: val x
  script: 'echo BADQOS >> REAL-RAN'
  stub: 'true' }
process NOSTUB   { input: val x; output: path 'f.txt'
  script: 'echo NOSTUB >> REAL-RAN; touch f.txt' }
process NEEDSFILE { input: path f
  script: 'echo NEEDSFILE >> REAL-RAN'
  stub: 'true' }
process READS    { input: path f
  script: 'echo READS >> REAL-RAN'
  stub: 'true' }
process PUBLISH  { publishDir params.outdir; input: val x; output: path 'r.txt'
  script: 'echo PUBLISH >> REAL-RAN; touch r.txt'
  stub: 'touch r.txt' }

workflow {
    if (params.input) channel.fromPath(params.input, checkIfExists: true).view()
    ch = channel.of('a', 'b')
    FITS(ch); HUGE(ch); LONGQ(ch); ESCALATE(ch); BADQOS(ch); PUBLISH(ch)
    NEEDSFILE(NOSTUB(ch))
    if (params.reads) READS(channel.fromPath(params.reads, checkIfExists: true))
}
params.input = null
params.reads = null
