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

# Configuration reference

Written for release 2.2.0. Every key goes in `ombrel.toml`.

- `lease_seconds` (default 90): how long a worker holds a job's lease before the coordinator may
  hand the job to another worker.
- `lease_renew_seconds` (default 30): how often a running worker renews its lease.
- `max_attempts` (default 4): how many times a job runs before it is marked failed.
- `drain_grace` (default 45): the seconds a worker gets to finish its job during a drain.
- `priority` (default `normal`): the job's place in the queue, one of `low`, `normal` or `high`.

# Limits

- A single job's payload may be at most 512 KiB; the coordinator refuses a larger job when it
  is submitted.
- A batch submitted in one call may hold at most 2 MiB of payload in total.
- A queue holds at most 20000 waiting jobs.
- A job name is at most 48 characters.

# Operations

## Ports

The `watchtower` component listens on port 7421. Metrics are exported on port 7420.

## Backups

The coordinator's state store is backed up every night at 02:30 UTC, and each backup is kept for
14 days.

## Logs

Logs rotate every day at 03:15 UTC.

## Draining a worker

Run `ombrel drain <host>`. Each worker on that host finishes its current job within the
`drain_grace` period, then stops.

# Changelog

## 2.4.0 - 2026-06-02

- The `priority` key is deprecated in favour of `class`. Ombrel still accepts `priority` and maps
  it to the matching class; it will be removed in 3.0.
- The status page shows the last failure of each job.

## 2.3.0 - 2026-03-14

- The default of `max_attempts` is raised from 4 to 6.

## 2.2.0 - 2025-11-20

- New key `lease_renew_seconds`.
