# shellcheck shell=bash
# The shell of the dry run's tasks that are not to run their stub, written by
# nf-doctor preflight. Nextflow runs it as `/bin/bash THIS MODE SCRIPT [ARGS]`,
# for the task's .command.sh and for the wrapper's trace (.command.run
# nxf_trace), which runs as usual.
#
#   fail    the attempt fails without running anything, so it is retried.
#   nostub  the process has no stub: its script is not run, only what Nextflow
#           appends to it to capture env() and eval() outputs, so the task
#           succeeds without creating its files.
#
# A task with env() or eval() outputs needs a shell that Nextflow sees as Bash,
# hence /bin/bash in front of this file and no /bin/false or /bin/true.
mode=$1
shift
case $1 in
*/.command.sh)
    if [ "$mode" = fail ]; then
        exit 1
    fi
    sed -n '/^# capture process environment$/,$p' "$1" | /bin/bash
    exit 0
    ;;
esac
exec /bin/bash "$@"
