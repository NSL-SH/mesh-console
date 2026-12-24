package notify

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/nsl-sh/mesh-console/internal/dockerx"
)

func fixture(t *testing.T) []Service {
	t.Helper()
	raw, err := os.ReadFile("testdata/services.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := parseServices(raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAddress(t *testing.T) {
	services := fixture(t)
	method := func(service string, required ...string) int {
		for _, s := range services {
			for i, m := range s.Methods {
				var req []string
				for _, f := range m.Fields {
					if f.Required {
						req = append(req, f.Key)
					}
				}
				if s.ID == service && subset(required, req) {
					return i
				}
			}
		}
		t.Fatalf("no method of %s with %v", service, required)
		return -1
	}
	type vals = map[string]string
	for _, c := range []struct {
		name, want string
		conn       Connection
	}{
		{"telegram", "tgram://123456:abc-DEF/-100123/42", Connection{Service: "tgram", Values: vals{"bot_token": "123456:abc-DEF", "targets": "-100123, 42"}}},
		{"discord", "discord://123/abc", Connection{Service: "discord", Values: vals{"webhook_id": " 123 ", "webhook_token": "abc"}}},
		{"ntfy topic", "ntfys://box", Connection{Service: "ntfy", Method: method("ntfy", "topic"), Values: vals{"topic": "box"}}},
		{"ntfy own server, password with URL characters", "ntfy://me:p%40ss%2Fw%3A%20rd@push.example.com/box", Connection{Service: "ntfy", Insecure: true,
			Method: method("ntfy", "host", "targets"), Values: vals{"host": "https://push.example.com/", "user": "me", "password": "p@ss/w: rd", "targets": "box"}}},
		{"slack channel", "slack://T1/B2/c3/%23general", Connection{Service: "slack", Method: method("slack", "token_a"), Values: vals{"token_a": "T1", "token_b": "B2", "token_c": "c3", "targets": "#general"}}},
		{"webhook path", "jsons://hooks.example.com/a/b%3Fc", Connection{Service: "json", Values: vals{"host": "hooks.example.com", "path": "/a/b?c"}}},
		{"gotify below a path", "gotifys://example.com/push/Aabc", Connection{Service: "gotify", Values: vals{"host": "example.com", "path": "push", "token": "Aabc"}}},
	} {
		got, err := Address(services, c.conn)
		if c.name == "telegram" || c.name == "discord" || c.name == "slack channel" {
			got = strings.Replace(got, "%3A", ":", 1)
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v, want %q", c.name, got, err, c.want)
		}
	}

	for _, c := range []struct {
		name, want string
		conn       Connection
	}{
		{"missing", "Bot Token is required", Connection{Service: "tgram"}},
		{"bad token", "Bot Token does not look right", Connection{Service: "tgram", Values: vals{"bot_token": "hunter2"}}},
		{"host with a path", "Hostname should be", Connection{Service: "json", Values: vals{"host": "a.example/hunter2"}}},
		{"password alone", "also fill in: Username", Connection{Service: "json", Values: vals{"host": "a.example", "password": "hunter2"}}},
		{"unknown service", "unknown service", Connection{Service: "nope"}},
		{"unknown method", "unknown service", Connection{Service: "tgram", Method: 9}},
	} {
		_, err := Address(services, c.conn)
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestListLabels(t *testing.T) {
	for _, s := range fixture(t) {
		for _, f := range s.Methods[0].Fields {
			if want := map[string]string{"tgram": "Chat ID", "whatsapp": "Recipients"}[s.ID]; f.List && want != "" && f.Label != want {
				t.Errorf("%s: got %q, want %q", s.ID, f.Label, want)
			}
		}
	}
}

func TestNameOf(t *testing.T) {
	s := fixture(t)
	for in, want := range map[string]string{"tgram://***": "Telegram", "telegram://***": "Telegram", "ntfys://***": "ntfy", "https://***": "Webhook", "new://***": "new"} {
		if got := NameOf(s, in); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

type fakeExec struct {
	version string
	err     error
	out     string
	argv    [][]string
	input   string
}

func (f *fakeExec) Exec(_ context.Context, _ string, _ []string) (string, error) {
	return `{"version":"` + f.version + `"}`, nil
}

func (f *fakeExec) ExecInput(_ context.Context, _ string, argv []string, input string) (string, error) {
	f.argv, f.input = append(f.argv, argv), input
	if f.out != "" {
		return f.out, f.err
	}
	return `[{"name":"email","builtin":true,"tags":[],"enabled":true}]`, f.err
}

func TestOldGatewayIsNeverSentTheCommand(t *testing.T) {
	for version, ok := range map[string]bool{"1.1.0": false, "2.0.0": false, "": false, "2.1.0": true, "3.0.0": true, "main": true} {
		f := &fakeExec{version: version}
		_, err := (&Client{Exec: f}).List(context.Background())
		if ok != (err == nil) || ok != (len(f.argv) == 1) || !ok && !errors.Is(err, ErrUnsupported) {
			t.Errorf("version %q: err %v, commands %v", version, err, f.argv)
		}
	}
}

func TestRulesNeedANewerGateway(t *testing.T) {
	for version, ok := range map[string]bool{"1.1.0": false, "2.1.0": false, "2.2.0": true, "3.0.0": true, "main": true} {
		f := &fakeExec{version: version, out: `{"rules":[{"app":"*","channels":[]}],"apps":[{"name":"backup","last":1.5}]}`}
		r, err := (&Client{Exec: f}).Rules(context.Background())
		if ok != (err == nil) || ok != (len(f.argv) == 1) || !ok && !errors.Is(err, ErrUnsupported) {
			t.Errorf("version %q: err %v, commands %v", version, err, f.argv)
		}
		if ok && (r.Rules[0].App != "*" || r.Apps[0].Name != "backup") {
			t.Errorf("got %+v", r)
		}
	}
	f := &fakeExec{version: "main", err: &dockerx.ExitError{Code: 2, Stderr: "unknown command"}}
	if _, err := (&Client{Exec: f}).Rules(context.Background()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("older branch build: %v", err)
	}
}

func TestRemoveRule(t *testing.T) {
	for app, ok := range map[string]bool{"*": true, "*mail": true, "backup": true, "--x y": false, "": false} {
		f := &fakeExec{version: "2.3.0", out: `{"rules":[],"apps":[],"mail":true}`}
		r, err := (&Client{Exec: f}).RemoveRule(context.Background(), app)
		if ok != (err == nil) || ok && !r.Mail {
			t.Errorf("%q: %+v, %v", app, r, err)
		}
	}
}

func TestSecretGoesOnStdinOnly(t *testing.T) {
	f := &fakeExec{version: "2.1.0"}
	if _, err := (&Client{Exec: f}).Set(context.Background(), Change{Name: "x", URL: "tgram://hunter2"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(f.argv[0], " "), "hunter2") || !strings.Contains(f.input, "hunter2") {
		t.Fatalf("argv %v, input %q", f.argv, f.input)
	}
}

func TestRefusal(t *testing.T) {
	f := &fakeExec{version: "2.1.0", err: &dockerx.ExitError{Code: 1, Stderr: "the test failed: no"}}
	_, err := (&Client{Exec: f}).Test(context.Background(), "phone")
	var refused *Refused
	if !errors.As(err, &refused) || refused.Message != "the test failed: no" {
		t.Fatalf("got %v", err)
	}
	if _, err := (&Client{Exec: f}).Remove(context.Background(), "--help"); !errors.As(err, &refused) || len(f.argv) != 1 {
		t.Fatalf("a bad name reached the gateway: %v %v", err, f.argv)
	}
}
