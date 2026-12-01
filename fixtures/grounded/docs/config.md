# Configuration reference

Written for release 2.2.0. Every key goes in `ombrel.toml`.

- `lease_seconds` (default 90): how long a worker holds a job's lease before the coordinator may
  hand the job to another worker.
- `lease_renew_seconds` (default 30): how often a running worker renews its lease.
- `max_attempts` (default 4): how many times a job runs before it is marked failed.
- `drain_grace` (default 45): the seconds a worker gets to finish its job during a drain.
- `priority` (default `normal`): the job's place in the queue, one of `low`, `normal` or `high`.
