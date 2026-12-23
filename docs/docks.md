# Booking service tasks

[docks.json](../suites/golden/docks.json) gives each agent a fresh copy of the same
[two-dock booking service](../fixtures/docks/service.go). Four independent changes cover
cancellation, rescheduling, the first available slot and a utilization report. The service
uses minutes from midnight and half-open intervals. Its public tests cover conflicts,
adjacent slots, input validation and competing requests.

The scenarios come from the [datagen booking recipe](https://github.com/cristiangirlea/datagen/blob/main/examples/docks.json).
The recipe fixes the required behavior and test command. To refresh the suite, generate
all four records with `datagen run`, check the records with the bridge's `redact` task and
review the scenarios against the requirements. Then run the importer on the dataset directory.

```bash
python -B scripts/build_docks.py DATASET docks-review.json
```

The importer checks the manifest, task order and allowed command. It adds the golden suite
settings and a hidden test per task. Check the diff before replacing the suite. A hash binds
the data to its manifest but cannot establish who wrote either file. Only use trusted inputs.

Run `python -B -m unittest discover -s scripts -p test_build_docks.py` to test the importer,
`go test -count=1 ./fixtures/docks/` for the base service and
`go test -count=1 -run '^TestDocks' ./scripts/` for the offline checks. The latter run
the gates with the unchanged service, a working implementation and ten faulty variants
across the four tasks. Agent runs stay local and separate from CI.
