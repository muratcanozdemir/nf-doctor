// Four failures to try `nf-doctor explain` on:
//   nextflow run main.nf --case memory|command|time|retry
params.case = 'memory'

process MEMORY {
    memory '50 MB'
    script: "python3 -c 'bytearray(600 * 1024 * 1024)'"
}

process COMMAND {
    script: 'this_tool_is_not_installed --help'
}

process TIME {
    time '1 min'
    script: 'sleep 200'
}

// Fails once, then succeeds: explain reports it as recovered.
process RETRY {
    errorStrategy 'retry'
    maxRetries 1
    script: "test ${task.attempt} -ge 2"
}

workflow {
    if (params.case == 'memory') MEMORY()
    if (params.case == 'command') COMMAND()
    if (params.case == 'time') TIME()
    if (params.case == 'retry') RETRY()
}
