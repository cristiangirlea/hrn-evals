# Limits

- A single job's payload may be at most 512 KiB; the coordinator refuses a larger job when it
  is submitted.
- A batch submitted in one call may hold at most 2 MiB of payload in total.
- A queue holds at most 20000 waiting jobs.
- A job name is at most 48 characters.
