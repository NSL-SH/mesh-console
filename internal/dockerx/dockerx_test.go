package dockerx

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseHandshakes(t *testing.T) {
	out := "wg0\tAAAApeerkey=\t1790000000\nwg1\tBBBBpeer=\t0\nnoise\n"
	hs := ParseHandshakes(out)
	if len(hs) != 2 {
		t.Fatalf("got %d", len(hs))
	}
	if hs[0].Interface != "wg0" || !hs[0].Last.Equal(time.Unix(1790000000, 0)) || hs[0].Never {
		t.Fatalf("hs[0] = %+v", hs[0])
	}
	if !hs[1].Never {
		t.Fatalf("hs[1] = %+v", hs[1])
	}
}

func TestHealthFromStatus(t *testing.T) {
	for in, want := range map[string]string{
		"Up 2 hours (healthy)":           "healthy",
		"Up 1 second (health: starting)": "starting",
		"Up 3 days (unhealthy)":          "unhealthy",
		"Up 3 days":                      "",
	} {
		if got := healthFromStatus(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

// A verb's JSON line longer than what a response shows stays whole in Output (the
// guard's status passed 16 KB on a test box and could not be parsed once cut), while
// the JSON a response carries is still the tail.
func TestRunResultKeepsWholeOutputShowsTail(t *testing.T) {
	line := `{"bans":"` + strings.Repeat("x", 20000) + `"}`
	r := RunResult{ExitCode: 0, Output: "log line\n" + line}
	if !strings.HasSuffix(r.Output, line) {
		t.Fatal("Output lost its head")
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct{ Output string }
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(wire.Output, "…") || len(wire.Output) != len("…")+shownRunOutput {
		t.Fatalf("wire output: %d bytes, want the %d-byte tail", len(wire.Output), shownRunOutput)
	}
	if r.Shown() != wire.Output {
		t.Fatal("Shown differs from the JSON form")
	}
	if short := (RunResult{Output: "ok"}); short.Shown() != "ok" {
		t.Fatalf("short output = %q", short.Shown())
	}
	// Through a pointer, as the handlers pass it.
	b2, _ := json.Marshal(map[string]any{"result": &r})
	if len(b2) > shownRunOutput+200 {
		t.Fatalf("pointer form not trimmed: %d bytes", len(b2))
	}
}
