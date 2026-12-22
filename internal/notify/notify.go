// Package notify manages the box's notification channels: where the owner receives
// what POST http://notification:8080/notify sends.
//
// The mail gateway (github.com/nsl-sh/mail-gateway, container `smtp`) stores and
// delivers them from 2.1.0. It has no settings API on the network; its `channels`
// command, run through docker exec, is the only way in. A channel's address holds
// tokens: it goes in on stdin and never comes back out.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsl-sh/mesh-console/internal/dockerx"
	"github.com/nsl-sh/mesh-console/internal/mail"
)

const command = "/app/mail-gateway"

// Endpoint is where apps on the pcs network post notifications.
const Endpoint = "http://notification:8080/notify"

// EmailChannel is the built-in channel: the owner's address, through the relay.
const EmailChannel = "email"

// ErrUnsupported means the box runs a mail gateway without notifications.
var ErrUnsupported = errors.New("this box's mail gateway is too old for notifications; update the box first")

// Execer runs a command in a container (dockerx.Client).
type Execer interface {
	Exec(ctx context.Context, name string, argv []string) (string, error)
	ExecInput(ctx context.Context, name string, argv []string, input string) (string, error)
}

// Refused is a request the gateway turned down, in words meant for the owner.
type Refused struct{ Message string }

func (e *Refused) Error() string { return e.Message }

// Channel is what the gateway tells about one. URL is masked: "tgram://***".
type Channel struct {
	Name        string   `json:"name"`
	Builtin     bool     `json:"builtin"`
	URL         string   `json:"url"`
	Tags        []string `json:"tags"`
	Enabled     bool     `json:"enabled"`
	LastOK      *float64 `json:"lastOk"`
	LastError   *string  `json:"lastError"`
	LastErrorAt *float64 `json:"lastErrorAt"`
}

// Change creates a channel, or changes the fields it holds of an existing one.
type Change struct {
	Name    string    `json:"name"`
	URL     string    `json:"url,omitempty"`
	Tags    *[]string `json:"tags,omitempty"`
	Enabled *bool     `json:"enabled,omitempty"`
}

type Client struct {
	Exec      Execer
	Container string

	mu       sync.Mutex
	services []Service
	loadedAt time.Time
}

func (c *Client) List(ctx context.Context) ([]Channel, error) { return c.run(ctx, "", "list") }

func (c *Client) Set(ctx context.Context, ch Change) ([]Channel, error) {
	in, err := json.Marshal(ch)
	if err != nil {
		return nil, err
	}
	return c.run(ctx, string(in), "set")
}

func (c *Client) Remove(ctx context.Context, name string) ([]Channel, error) {
	return c.named(ctx, "remove", name)
}

// Test sends a test notification to one channel and waits for the outcome.
func (c *Client) Test(ctx context.Context, name string) ([]Channel, error) {
	return c.named(ctx, "test", name)
}

// ValidName is the gateway's own rule. Checked here too because a name is an argument.
var ValidName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func (c *Client) named(ctx context.Context, verb, name string) ([]Channel, error) {
	if !ValidName.MatchString(name) {
		return nil, &Refused{"there is no such channel"}
	}
	return c.run(ctx, "", verb, name)
}

func (c *Client) run(ctx context.Context, input string, args ...string) ([]Channel, error) {
	out, err := c.exec(ctx, input, args...)
	if err != nil {
		return nil, err
	}
	var chs []Channel
	if err := json.Unmarshal([]byte(out), &chs); err != nil {
		return nil, fmt.Errorf("unexpected answer from the mail gateway: %w", err)
	}
	return chs, nil
}

func (c *Client) exec(ctx context.Context, input string, args ...string) (string, error) {
	if err := c.supported(ctx); err != nil {
		return "", err
	}
	out, err := c.Exec.ExecInput(ctx, c.Container, append([]string{command, "channels"}, args...), input)
	var exit *dockerx.ExitError
	if errors.As(err, &exit) && exit.Code == 1 {
		return "", &Refused{exit.Stderr}
	}
	return out, err
}

// supported asks the version first: before 2.0 the gateway ignored a command it did
// not know and started a second mail server instead.
func (c *Client) supported(ctx context.Context) error {
	st, err := mail.ReadStats(ctx, c.Exec, c.Container)
	if errors.Is(err, mail.ErrUnsupported) {
		return ErrUnsupported
	}
	if err != nil {
		return err
	}
	if !hasChannels(st.Version) {
		return ErrUnsupported
	}
	return nil
}

func hasChannels(version string) bool {
	major, rest, ok := strings.Cut(version, ".")
	minor, _, _ := strings.Cut(rest, ".")
	x, err1 := strconv.Atoi(major)
	y, err2 := strconv.Atoi(minor)
	if !ok || err1 != nil || err2 != nil {
		return version != "" // a branch build ("main")
	}
	return x > 2 || x == 2 && y >= 1
}

// Services lists what a channel can be. It only changes with the gateway's image and
// takes 650 kB to say, so it is kept for a while.
func (c *Client) Services(ctx context.Context) ([]Service, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.services != nil && time.Since(c.loadedAt) < 10*time.Minute {
		return c.services, nil
	}
	out, err := c.exec(ctx, "", "services")
	if err != nil {
		return nil, err
	}
	services, err := parseServices([]byte(out))
	if err != nil {
		return nil, err
	}
	c.services, c.loadedAt = services, time.Now()
	return services, nil
}
