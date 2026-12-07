// One process per failure mode; select with --w.
process OK      { script: 'true' }
process OOM     { memory '50 MB'; script: "python3 -c 'a=bytearray(600*1024*1024)'" }
process BAD     { script: 'no_such_tool --x' }
process NOEXEC  { script: 'touch f; ./f' }
process EXIT3   { script: 'exit 3' }
process SLOW    { time '1 min'; script: 'sleep 200' }
process TIMEOUT { time '1 min'; clusterOptions '--signal=B:CONT@1'; script: 'sleep 200' }
process BIG     { memory '900 GB'; script: 'true' }
process SLEEPER { script: 'sleep 600' }
// Never starts: more time than partition short allows (EnforcePartLimits=NO).
process STUCK   { queue 'short'; time '1h'; script: 'true' }
process HELD    { clusterOptions '--hold'; script: 'true' }
process KILLED  { script: 'kill -9 0' }
process FULL    { script: 'echo x > /dev/full' }
process FLAKY   { errorStrategy 'retry'; maxRetries 2; script: "test ${task.attempt} -ge 2" }
process STUBBORN { errorStrategy { task.attempt < 2 ? 'retry' : 'ignore' }; maxRetries 2; script: 'exit 1' }
process MANY    { errorStrategy 'ignore'; input: val x; script: "exit $x" }
// Two tasks of one name: the first succeeds on retry, the second fails both times.
process SAME    { tag 'same'; errorStrategy { task.attempt < 2 ? 'retry' : 'ignore' }; maxRetries 1; input: val x
                  script: x == 1 ? "test ${task.attempt} -ge 2" : 'exit 1' }
process FAILFAST { script: 'sleep 20; exit 1' }
process LONG    { input: val x; script: 'sleep 300' }

workflow {
    if (params.w == 'ok') OK()
    if (params.w == 'oom') OOM()
    if (params.w == 'bad') BAD()
    if (params.w == 'noexec') NOEXEC()
    if (params.w == 'exit3') EXIT3()
    if (params.w == 'slow') SLOW()
    if (params.w == 'timeout') TIMEOUT()
    if (params.w == 'big') BIG()
    if (params.w == 'sleep') SLEEPER()
    if (params.w == 'stuck') { STUCK(); HELD() }
    if (params.w == 'killed') KILLED()
    if (params.w == 'full') FULL()
    if (params.w == 'flaky') FLAKY()
    if (params.w == 'stubborn') STUBBORN()
    if (params.w == 'many') MANY(channel.of(0, 1, 2))
    if (params.w == 'array') MANY(channel.of(0, 3))
    if (params.w == 'same') SAME(channel.of(1, 2))
    if (params.w == 'cascade') { FAILFAST(); LONG(channel.of(1, 2)) }
}
