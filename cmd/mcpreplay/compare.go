package main

import "slices"

// compareCalls finds the first place where the sequence of calls leaves the approved one. It
// returns how many calls match before it, and nil when all do.
func compareCalls(expected, actual []call) (int, *mismatch) {
	e, a := keys(expected), keys(actual)
	at := 0
	for at < len(e) && at < len(a) && e[at] == a[at] {
		at++
	}
	if at == len(e) && at == len(a) {
		return at, nil
	}
	m := mismatch{Step: at + 1, Expected: "no more calls", Actual: "no more calls", call: true}
	if at < len(e) {
		m.Expected = short(e[at])
	}
	if at < len(a) {
		m.Actual, m.Name = short(a[at]), actual[at].Step
	}
	missing, extra := inOrder(a[at:], e[at:]), inOrder(e[at:], a[at:])
	switch {
	case slices.Equal(slices.Sorted(slices.Values(e)), slices.Sorted(slices.Values(a))):
		m.Kind, m.Hint = "changed order", "the scenario makes the approved calls in another order"
	case !missing && !extra && slices.Contains(e[at:], a[at]) && slices.Contains(a[at:], e[at]):
		m.Kind, m.Hint = "changed order", "the approved call comes later, and other calls changed too"
	case missing || !extra && slices.Contains(e[at:], a[at]):
		m.Kind, m.Hint = "missing call", "the scenario no longer makes an approved call"
	case extra || slices.Contains(a[at:], e[at]):
		m.Kind, m.Hint = "extra call", "the scenario makes a call the baseline does not have"
	case expected[at].Tool == actual[at].Tool:
		d := diffValues("/arguments", expected[at].Arguments, actual[at].Arguments)[0]
		m.Kind, m.Where = "changed arguments", d.Where
		m.Expected, m.Actual = sides(d)
		m.Hint = "the scenario calls the same tool with other arguments"
	default:
		m.Kind, m.Hint = "different call", "the scenario calls another tool"
	}
	return at, &m
}

// inOrder reports whether all holds some, in the same order.
func inOrder(some, all []string) bool {
	for _, k := range all {
		if len(some) > 0 && some[0] == k {
			some = some[1:]
		}
	}
	return len(some) == 0
}

func keys(calls []call) []string {
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i] = c.key()
	}
	return out
}

// compareRecorded lists every difference between two recordings, in step order. After the first
// changed call the answers belong to different questions, so they are not compared.
func compareRecorded(expectedRepo string, expected []call, actualRepo string, actual []call) []mismatch {
	var out []mismatch
	if expectedRepo != actualRepo {
		out = append(out, mismatch{Kind: "repository", Expected: expectedRepo, Actual: actualRepo,
			Hint: "a file under repo/ changed since the approval; on Windows, check that git did not turn its line endings into CRLF"})
	}
	same, changed := compareCalls(expected, actual)
	for i := range same {
		e, a := expected[i], actual[i]
		note := func(kind string, d difference) {
			from, to := sides(d)
			out = append(out, mismatch{Step: i + 1, Name: a.Step, Kind: kind, Where: d.Where,
				Expected: from, Actual: to, Hint: "the answer differs from the approved one"})
		}
		if e.Outcome != a.Outcome {
			note("outcome", difference{"", &e.Outcome, &a.Outcome})
		}
		for _, d := range diffValues("", e.Result, a.Result) {
			note("result", d)
		}
	}
	if changed != nil {
		out = append(out, *changed)
	}
	return out
}

// sides shows both ends of a difference, cut to the stretch where they part.
func sides(d difference) (string, string) {
	switch {
	case d.Expected == nil:
		return "nothing", short(*d.Actual)
	case d.Actual == nil:
		return short(*d.Expected), "nothing"
	}
	return shortPair(*d.Expected, *d.Actual)
}
