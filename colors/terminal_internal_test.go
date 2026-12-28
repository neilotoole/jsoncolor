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
		{name: "force color, any value", env: map[string]string{"FORCE_COLOR": "always"}, enabled: true, ok: true},
		{name: "force color, true", env: map[string]string{"FORCE_COLOR": "true"}, enabled: true, ok: true},
		{name: "force color, level", env: map[string]string{"FORCE_COLOR": "3"}, enabled: true, ok: true},
		// As sq does, unlike force-color.org. supports-color takes only the
		// exact values "0" and "false".
		{name: "force color 0", env: map[string]string{"FORCE_COLOR": "0"}, ok: true},
		{name: "force color false", env: map[string]string{"FORCE_COLOR": "false"}, ok: true},
		{name: "force color FALSE, spaced", env: map[string]string{"FORCE_COLOR": " FALSE "}, ok: true},
		{name: "force color 0, spaced", env: map[string]string{"FORCE_COLOR": " 0 "}, ok: true},
		{name: "force color 00", env: map[string]string{"FORCE_COLOR": "00"}, enabled: true, ok: true},
		{name: "force color no", env: map[string]string{"FORCE_COLOR": "no"}, enabled: true, ok: true},
		{name: "force color 0 wins over terminal", env: map[string]string{"FORCE_COLOR": "0", "TERM": "xterm"}, ok: true},
		{name: "blank force color", env: map[string]string{"FORCE_COLOR": " "}, enabled: true, ok: true},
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
