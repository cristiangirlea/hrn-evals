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
