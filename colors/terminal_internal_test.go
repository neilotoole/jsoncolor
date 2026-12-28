package colors

import "testing"

func TestColorFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name        string
		env         map[string]string
		enabled, ok bool
	}{
		{name: "none"},
		{name: "no color", env: map[string]string{"NO_COLOR": "1"}, ok: true},
		{name: "no color, any value", env: map[string]string{"NO_COLOR": "0"}, ok: true},
		{name: "force color", env: map[string]string{"FORCE_COLOR": "1"}, enabled: true, ok: true},
		// force-color.org: any value that isn't empty forces color.
		{name: "force color, any value", env: map[string]string{"FORCE_COLOR": "0"}, enabled: true, ok: true},
		{name: "no color wins", env: map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, ok: true},
		{name: "dumb terminal", env: map[string]string{"TERM": "dumb"}, ok: true},
		{name: "force color wins over dumb", env: map[string]string{"TERM": "dumb", "FORCE_COLOR": "1"}, enabled: true, ok: true},
		{name: "other terminal", env: map[string]string{"TERM": "xterm-256color"}},
		{name: "empty values", env: map[string]string{"NO_COLOR": "", "FORCE_COLOR": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enabled, ok := colorFromEnv(func(k string) string { return tc.env[k] })
			if enabled != tc.enabled || ok != tc.ok {
				t.Fatalf("got (%v, %v), want (%v, %v)", enabled, ok, tc.enabled, tc.ok)
			}
		})
	}
}
