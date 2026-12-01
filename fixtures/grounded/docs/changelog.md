# Changelog

## 2.4.0 - 2026-06-02

- The `priority` key is deprecated in favour of `class`. Ombrel still accepts `priority` and maps
  it to the matching class; it will be removed in 3.0.
- The status page shows the last failure of each job.

## 2.3.0 - 2026-03-14

- The default of `max_attempts` is raised from 4 to 6.

## 2.2.0 - 2025-11-20

- New key `lease_renew_seconds`.
