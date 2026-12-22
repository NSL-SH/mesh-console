package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Service is one of Apprise's services, reduced to what a form needs.
type Service struct {
	ID   string `json:"id"` // its first scheme, e.g. "tgram"
	Name string `json:"name"`
	Help string `json:"help,omitempty"` // Apprise's page: where to get the tokens
	// Secure: the service can be reached with and without TLS, so the owner chooses.
	Secure  bool     `json:"secure"`
	Methods []Method `json:"methods"`

	schemes   []string // every scheme, for naming an existing channel
	plain     string
	encrypted string
}

// Method is one way of connecting to a service: Slack, for one, takes either a
// webhook's three tokens or an OAuth token.
type Method struct {
	Fields    []Field `json:"fields"`
	templates []string
}

type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	List     bool     `json:"list"`
	Options  []string `json:"options,omitempty"`

	pattern *regexp.Regexp
}

type rawToken struct {
	Name     string          `json:"name"`
	Type     string          `json:"type"`
	Required bool            `json:"required"`
	Private  bool            `json:"private"`
	Regex    []string        `json:"regex"`
	Values   json.RawMessage `json:"values"`
	Group    string          `json:"group"` // a Python set's text: "{'target_user'}"
}

type rawService struct {
	Name     string   `json:"service_name"`
	SetupURL string   `json:"setup_url"`
	Plain    []string `json:"protocols"`
	Secure   []string `json:"secure_protocols"`
	Details  struct {
		Templates []string            `json:"templates"`
		Tokens    map[string]rawToken `json:"tokens"`
	} `json:"details"`
}

// Names that say little outside Apprise.
var betterNames = map[string]string{
	"json": "Webhook (JSON)", "form": "Webhook (form)", "xml": "Webhook (XML)",
	"mailto": "Email (your own mail server)",
}

var placeholder = regexp.MustCompile(`\{(\w+)\}`)

func parseServices(raw []byte) ([]Service, error) {
	var doc struct {
		Services []rawService `json:"services"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("unexpected service list from the mail gateway: %w", err)
	}
	var out []Service
	for _, r := range doc.Services {
		s := Service{Name: r.Name, schemes: append(slices.Clone(r.Plain), r.Secure...)}
		if len(s.schemes) == 0 {
			continue
		}
		s.ID = s.schemes[0]
		if len(r.Plain) > 0 {
			s.plain = r.Plain[0]
		}
		if len(r.Secure) > 0 {
			s.encrypted = r.Secure[0]
		}
		s.Secure = s.plain != "" && s.encrypted != ""
		if n := betterNames[s.ID]; n != "" {
			s.Name = n
		}
		if strings.HasPrefix(r.SetupURL, "https://") {
			s.Help = r.SetupURL
		}
		r.Details.Templates = withPaths(r.Details.Templates)
		s.Methods = methods(r)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func keysOf(template string) []string {
	var keys []string
	for _, m := range placeholder.FindAllStringSubmatch(template, -1) {
		if m[1] != "schema" && !slices.Contains(keys, m[1]) {
			keys = append(keys, m[1])
		}
	}
	return keys
}

func subset(a, b []string) bool {
	for _, k := range a {
		if !slices.Contains(b, k) {
			return false
		}
	}
	return true
}

// withPaths adds the variants of webhook addresses Apprise accepts but does not list:
// it shows a path only next to a user, a password and a port.
func withPaths(templates []string) []string {
	if !slices.ContainsFunc(templates, func(t string) bool { return strings.HasSuffix(t, "{path}") }) {
		return templates
	}
	out := slices.Clone(templates)
	for _, t := range templates {
		if strings.HasSuffix(t, "{host}") || strings.HasSuffix(t, "{port}") {
			if p := t + "{path}"; !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// methods groups the address templates: each one that contains no other is a method,
// and the templates that extend it bring its optional fields.
func methods(r rawService) []Method {
	var bases [][]string
	for _, t := range r.Details.Templates {
		keys := keysOf(t)
		minimal := !slices.ContainsFunc(bases, func(b []string) bool { return subset(b, keys) && subset(keys, b) })
		for _, other := range r.Details.Templates {
			if o := keysOf(other); len(o) < len(keys) && subset(o, keys) {
				minimal = false
			}
		}
		if minimal {
			bases = append(bases, keys)
		}
	}
	var out []Method
	for _, base := range bases {
		m := Method{}
		order := slices.Clone(base)
		for _, t := range r.Details.Templates {
			keys := keysOf(t)
			if !subset(base, keys) {
				continue
			}
			m.templates = append(m.templates, t)
			for _, k := range keys {
				if !slices.Contains(order, k) {
					order = append(order, k)
				}
			}
		}
		for _, k := range order {
			t := r.Details.Tokens[k]
			f := Field{Key: k, Label: t.Name, Required: t.Required || slices.Contains(base, k), Secret: t.Private,
				List: strings.HasPrefix(t.Type, "list:")}
			if f.List {
				f.Label = listLabel(r, t)
			}
			if f.Label == "" {
				f.Label = k
			}
			if strings.HasPrefix(t.Type, "choice:") {
				_ = json.Unmarshal(t.Values, &f.Options)
			}
			if len(t.Regex) > 0 && !f.List {
				expr := t.Regex[0]
				if len(t.Regex) > 1 && strings.Contains(t.Regex[1], "i") {
					expr = "(?i)" + expr
				}
				f.pattern, _ = regexp.Compile(expr) // Python's; one Go cannot read is left to the gateway
			}
			m.Fields = append(m.Fields, f)
		}
		out = append(out, m)
	}
	return out
}

var quoted = regexp.MustCompile(`'(\w+)'`)

// listLabel says what a list holds when it is one kind of thing ("Chat ID" rather
// than Apprise's "Targets").
func listLabel(r rawService, t rawToken) string {
	kinds := quoted.FindAllStringSubmatch(t.Group, -1)
	if len(kinds) == 1 {
		if name := strings.TrimPrefix(r.Details.Tokens[kinds[0][1]].Name, "Target "); name != "" {
			return name
		}
	}
	return "Recipients"
}

// Connection is a filled-in service form.
type Connection struct {
	Service  string            `json:"service"`
	Method   int               `json:"method"`
	Insecure bool              `json:"insecure"`
	Values   map[string]string `json:"values"`
}

var validHost = regexp.MustCompile(`^[A-Za-z0-9._-]+(:\d{1,5})?$|^\[[0-9A-Fa-f:]+\](:\d{1,5})?$`)

// Address turns a filled-in form into the Apprise address. Its errors name fields,
// never their values.
func Address(services []Service, c Connection) (string, error) {
	i := slices.IndexFunc(services, func(s Service) bool { return s.ID == c.Service })
	if i < 0 || c.Method < 0 || c.Method >= len(services[i].Methods) {
		return "", errors.New("unknown service")
	}
	s := services[i]
	m := s.Methods[c.Method]

	values := map[string]string{}
	var filled []string
	for _, f := range m.Fields {
		v := strings.TrimSpace(c.Values[f.Key])
		if f.Key == "host" {
			_, after, found := strings.Cut(v, "://")
			if found {
				v = after
			}
			v = strings.TrimRight(v, "/")
		}
		if v == "" {
			if f.Required {
				return "", fmt.Errorf("%s is required", f.Label)
			}
			continue
		}
		if f.Key == "host" && !validHost.MatchString(v) {
			return "", fmt.Errorf("%s should be a name like push.example.com, without a path", f.Label)
		}
		if f.pattern != nil && !f.pattern.MatchString(v) {
			return "", fmt.Errorf("%s does not look right", f.Label)
		}
		values[f.Key] = v
		filled = append(filled, f.Key)
	}

	template := ""
	var missing []string
	for _, t := range m.templates {
		keys := keysOf(t)
		if !subset(filled, keys) {
			continue
		}
		if len(keys) == len(filled) {
			template, missing = t, nil
			break
		}
		if lacking := slices.DeleteFunc(keys, func(k string) bool { return slices.Contains(filled, k) }); missing == nil || len(lacking) < len(missing) {
			missing = lacking
		}
	}
	if template == "" {
		if missing == nil {
			return "", errors.New("these fields cannot be used together")
		}
		labels := make([]string, len(missing))
		for i, k := range missing {
			labels[i] = m.Fields[slices.IndexFunc(m.Fields, func(f Field) bool { return f.Key == k })].Label
		}
		return "", fmt.Errorf("with these fields, also fill in: %s", strings.Join(labels, ", "))
	}

	scheme := s.encrypted
	if scheme == "" || c.Insecure && s.plain != "" {
		scheme = s.plain
	}
	var b strings.Builder
	last := 0
	for _, at := range placeholder.FindAllStringSubmatchIndex(template, -1) {
		b.WriteString(template[last:at[0]])
		last = at[1]
		key := template[at[2]:at[3]]
		if key == "schema" {
			b.WriteString(scheme)
			continue
		}
		f := m.Fields[slices.IndexFunc(m.Fields, func(f Field) bool { return f.Key == key })]
		switch {
		case key == "host":
			b.WriteString(values[key])
		case key == "path":
			b.WriteString(pathValue(values[key], strings.HasSuffix(template[:at[0]], "/"), strings.HasPrefix(template[last:], "{")))
		case f.List:
			var items []string
			for _, item := range strings.FieldsFunc(values[key], func(r rune) bool { return strings.ContainsRune(", \n\t", r) }) {
				items = append(items, escape(item))
			}
			b.WriteString(strings.Join(items, "/"))
		default:
			b.WriteString(escape(values[key]))
		}
	}
	b.WriteString(template[last:])
	return b.String(), nil
}

// escape encodes everything with a meaning in a URL; QueryEscape's "+" for a space is
// a form's convention, not a path's.
func escape(v string) string { return strings.ReplaceAll(url.QueryEscape(v), "+", "%20") }

func pathValue(v string, afterSlash, beforeField bool) string {
	parts := strings.Split(strings.Trim(v, "/"), "/")
	for i := range parts {
		parts[i] = escape(parts[i])
	}
	v = strings.Join(parts, "/")
	if !afterSlash {
		v = "/" + v
	}
	if beforeField && !strings.HasSuffix(v, "/") {
		v += "/"
	}
	return v
}

// NameOf is the service of a masked channel address.
func NameOf(services []Service, masked string) string {
	scheme, _, _ := strings.Cut(masked, "://")
	for _, s := range services {
		if slices.Contains(s.schemes, scheme) {
			return s.Name
		}
	}
	if scheme == "https" || scheme == "http" {
		return "Webhook"
	}
	return scheme
}
