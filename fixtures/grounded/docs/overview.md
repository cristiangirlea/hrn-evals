# Ombrel overview

Ombrel is the job scheduler the Varn data team runs for its nightly imports. This handbook
covers release 2.4.0, the current one.

A coordinator hands jobs to workers. Each worker holds a lease on the job it runs, and a job
whose lease runs out goes back on the queue for another worker.

A fresh install starts 6 workers on each host. The coordinator keeps its state in a small
embedded store, and the `watchtower` component serves the status page, which shows every queue,
every lease and the last failure of each job.

Ombrel reads its settings from `ombrel.toml` next to the binary. The configuration reference
lists the keys, and the changelog says what each release changed.
