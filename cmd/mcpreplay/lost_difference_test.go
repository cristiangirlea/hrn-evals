package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// encoding/json reads every unpaired surrogate as U+FFFD, so two different answers would look the same.
func TestUnpairedSurrogatesAreRefused(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		`"\ud83d"`, `"\uD83E"`, `"\ude00"`, `"a\ud83d b"`, `"\ud83d\ud83d\ude00"`, `"\ud83d\u0041"`, `"\ud83d\\ude00"`,
		`"\\\ud83d"`, `{"\ud83d":1}`, `[{"a":"\udfff"}]`,
	} {
		if v, err := parseJSON([]byte(in)); err == nil || !strings.Contains(err.Error(), "surrogate") {
			t.Errorf("%s was read as %s (%v)", in, compact(v), err)
		}
	}
	for in, want := range map[string]string{
		`"\ud83d\ude00"`:             "\U0001F600",
		`"\uD83D\uDE00\ud83d\ude01"`: "\U0001F600\U0001F601",
		`"\\ud83d"`:                  `\ud83d`,
		`"\\\\ud83d"`:                `\\ud83d`,
		`"\ufffd` + "\uFFFD" + `"`:   "\uFFFD\uFFFD",
		`"\ud7ff\ue000"`:             "\uD7FF\uE000",
	} {
		if v, err := parseJSON([]byte(in)); err != nil || v != want {
			t.Errorf("%s: got %q %v, want %q", in, v, err, want)
		}
	}
	if _, err := parseJSON([]byte(`"\ud83d\uzzzz"`)); err == nil {
		t.Error("a broken escape was read")
	}
}

func TestMalformedAnswersAreRefused(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"content":[{"type":"text","text":"a"},{"type":"text","text":["a","b"]}]}`: "/content/1/text",
		`{"content":[{"type":"text","text":null}]}`:                                 "/content/0/text",
		`{"content":[{"type":"text","text":{"a":"b"}}]}`:                            "/content/0/text",
		`{"content":[{"type":"resource","resource":{"uri":"u","text":["a"]}}]}`:     "/content/0/resource/text",
		`{"content":[],"isError":"true"}`:                                           "/isError",
		`{"content":[],"isError":null}`:                                             "/isError",
		`{"content":[{"type":"text","text":"a\nb"},{"type":"text","text":""}]}`:     "",
		`{"content":[{"type":"image","data":"aa"}],"isError":true}`:                 "",
		`{"structuredContent":{"text":["a"],"isError":"no"},"isError":false}`:       "",
		`{"content":[{"type":"resource","resource":{"uri":"u","blob":"aa"}}]}`:      "",
		`{}`: "",
	} {
		v, err := parseJSON([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		err = checkResult(v.(map[string]any))
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want+" is not") {
			t.Errorf("%s: got %v, want %q", in, err, want)
		}
	}
}

func TestAMalformedAnswerInALaterReplayIsAnError(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, `{"schema":"mcpreplay.scenario/1","objective":"Find alpha.","steps":[
 {"name":"first","tool":"read","arguments":{"file":"a.txt"},"expect":{"outcome":"ok","mentions":["alpha"]}}]}`)
	mode := "second-lists:" + filepath.Join(t.TempDir(), "asked")
	code, s := replayJSON(t, mode, suite)
	if code != 2 || s.Status != statusError || !strings.Contains(s.Error, "replay 2") || !strings.Contains(s.Error, "/content/0/text is not a string") {
		t.Errorf("exit %d: %+v", code, s)
	}
}
