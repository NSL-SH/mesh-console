package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/nsl-sh/mesh-console/internal/notify"
)

// The Notifications page: the owner's channels, kept by the mail gateway.

type channelView struct {
	notify.Channel
	Service string `json:"service"`
}

func (s *Server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	chs, err := s.notify.List(ctx)
	if errors.Is(err, notify.ErrUnsupported) {
		writeJSON(w, http.StatusOK, map[string]any{"supported": false, "message": err.Error()})
		return
	}
	s.writeChannels(ctx, w, chs, err)
}

func (s *Server) handleNotificationServices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	services, err := s.notify.Services(ctx)
	if err != nil {
		notifyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": services})
}

// handleSetChannel creates or changes a channel. The address comes from a service's
// form (connection), or as typed (address); without either, an existing one is kept.
func (s *Server) handleSetChannel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string             `json:"name"`
		Create     bool               `json:"create"`
		Connection *notify.Connection `json:"connection"`
		Address    string             `json:"address"`
		Tags       *[]string          `json:"tags"`
		Enabled    *bool              `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	change := notify.Change{Name: req.Name, URL: strings.TrimSpace(req.Address), Tags: req.Tags, Enabled: req.Enabled}
	if req.Connection != nil {
		services, err := s.notify.Services(ctx)
		if err != nil {
			notifyError(w, err)
			return
		}
		if change.URL, err = notify.Address(services, *req.Connection); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if req.Create {
		// `set` would silently replace a channel of that name.
		chs, err := s.notify.List(ctx)
		if err != nil {
			notifyError(w, err)
			return
		}
		for _, c := range chs {
			if c.Name == req.Name {
				writeError(w, http.StatusConflict, "there is already a channel named "+req.Name)
				return
			}
		}
	}
	chs, err := s.notify.Set(ctx, change)
	s.writeChannels(ctx, w, chs, err)
}

func (s *Server) handleRemoveChannel(w http.ResponseWriter, r *http.Request) {
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	chs, err := s.notify.Remove(ctx, chi.URLParam(r, "name"))
	s.writeChannels(ctx, w, chs, err)
}

func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	name := chi.URLParam(r, "name")
	if name == notify.EmailChannel && !s.takeTestMail(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	chs, err := s.notify.Test(ctx, name)
	s.writeChannels(ctx, w, chs, err)
}

func (s *Server) handleSetRule(w http.ResponseWriter, r *http.Request) {
	var rule notify.Rule
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&rule); err != nil || rule.Channels == nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	s.changeRules(w, r, func(ctx context.Context) error { _, err := s.notify.SetRule(ctx, rule); return err })
}

func (s *Server) handleRemoveRule(w http.ResponseWriter, r *http.Request) {
	app := chi.URLParam(r, "app")
	s.changeRules(w, r, func(ctx context.Context) error { _, err := s.notify.RemoveRule(ctx, app); return err })
}

func (s *Server) changeRules(w http.ResponseWriter, r *http.Request, change func(context.Context) error) {
	if s.notify == nil {
		writeError(w, http.StatusServiceUnavailable, "docker socket unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := change(ctx); err != nil {
		notifyError(w, err)
		return
	}
	chs, err := s.notify.List(ctx)
	s.writeChannels(ctx, w, chs, err)
}

// takeTestMail claims the one test email allowed per minute, or answers 429.
func (s *Server) takeTestMail(w http.ResponseWriter) bool {
	s.mailMu.Lock()
	defer s.mailMu.Unlock()
	if wait := testMailEvery - time.Since(s.lastTestMail); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "a test email was just sent; wait a minute before sending another")
		return false
	}
	s.lastTestMail = time.Now()
	return true
}

func (s *Server) writeChannels(ctx context.Context, w http.ResponseWriter, chs []notify.Channel, err error) {
	if err != nil {
		notifyError(w, err)
		return
	}
	// After the change: removing a channel also changes rules. Absent on a gateway
	// without rules.
	rules, rulesErr := s.notify.Rules(ctx)
	if rulesErr != nil && !errors.Is(rulesErr, notify.ErrUnsupported) {
		notifyError(w, rulesErr)
		return
	}
	services, _ := s.notify.Services(ctx) // only names: without them the scheme shows
	views := make([]channelView, len(chs))
	for i, c := range chs {
		views[i] = channelView{Channel: c}
		if !c.Builtin {
			views[i].Service = notify.NameOf(services, c.URL)
		}
	}
	out := map[string]any{"supported": true, "channels": views, "endpoint": notify.Endpoint}
	if rules != nil {
		out["rules"], out["apps"], out["mailRules"] = rules.Rules, rules.Apps, rules.Mail
	}
	if env, err := s.env(); err == nil {
		out["ownerEmail"] = orDefault(env.Get("SMTP_TO"), env.Get("EMAIL"))
	}
	writeJSON(w, http.StatusOK, out)
}

func notifyError(w http.ResponseWriter, err error) {
	var refused *notify.Refused
	switch {
	case errors.As(err, &refused):
		writeError(w, http.StatusUnprocessableEntity, refused.Message)
	case errors.Is(err, notify.ErrUnsupported):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "the mail gateway did not answer in time")
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
}
