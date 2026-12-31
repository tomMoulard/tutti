package sandbox

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ code, want string }{
		"the last value":           {"const price = 12.5; price * 2", "25"},
		"a text":                   {"message.toUpperCase()", "HELLO \"BOB\"\u2028"},
		"the prints, then a value": {"console.log('a'); print('b'); [1, 2]", "a\nb\n[1,2]"},
		"no value":                 {"let x = 1;", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Run(t.Context(), c.code, map[string]string{"message": "Hello \"Bob\"\u2028"})
			if err != nil || got != strings.TrimSpace(c.want) {
				t.Errorf("result = %q, %v", got, err)
			}
		})
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	var broken CodeError
	for name, c := range map[string]struct {
		code string
		want any
	}{
		"a loop":             {"while (true) {}", ErrTime},
		"a slow expression":  {"/(a+)+$/.test('a'.repeat(40) + 'b')", ErrTime},
		"a long pause":       {"import('qjs:os').then((os) => os.sleep(1e9)); while (true) {}", ErrTime},
		"too much text":      {"while (true) print('a')", ErrOutput},
		"too much memory":    {"const all = []; while (true) all.push(new Uint8Array(1 << 20))", &broken},
		"a call without end": {"const f = () => f() + 1; f()", &broken},
		"an unknown name":    {"nothing.here", &broken},
		"a mistake":          {"let = = 1", &broken},
		"an early end":       {"import('qjs:std').then((std) => std.exit(3))", &broken},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Run(t.Context(), c.code, nil)
			var fits bool
			if target, ok := c.want.(*CodeError); ok {
				fits = errors.As(err, target)
			} else {
				fits = errors.Is(err, c.want.(error)) //nolint:forcetypeassert // The table has only these two.
			}
			if !fits {
				t.Errorf("result = %.80q, %v", got, err)
			}
		})
	}
}

// The code can load the modules of the shell, and they find nothing.
func TestNothingOutside(t *testing.T) {
	t.Setenv("TUTTI_SECRET", "secret")
	for name, code := range map[string]string{
		"a file":       "std.loadFile('/etc/hosts')",
		"a folder":     "os.readdir('/')[0].length",
		"a new file":   "std.open('/tmp/tutti', 'w')",
		"a variable":   "std.getenv('TUTTI_SECRET') ?? null",
		"the settings": "Object.keys(std.getenviron?.() ?? {}).length || null",
		"a program":    "os.exec?.(['id']) ?? null",
		"the web":      "std.urlGet?.('http://127.0.0.1') ?? null",
	} {
		code = "let out; Promise.all([import('qjs:std'), import('qjs:os')]).then(([std, os]) => print(JSON.stringify(" + code + ")), (e) => print('no ' + e)); undefined"
		got, err := Run(t.Context(), code, nil)
		if err != nil || (got != "null" && got != "0") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestRunStopsWithItsRequest(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 10 { // A free place and the end of the request can win.
		if _, err := Run(ctx, "1", nil); !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v", err)
		}
	}
}
