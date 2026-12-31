package connector

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"
)

func TestDidNotLeave(t *testing.T) {
	t.Parallel()
	dial := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	for name, x := range map[string]struct {
		err  error
		want bool
	}{
		"no error":              {nil, false},
		"the server refused":    {errors.New("refused"), false},
		"no connection":         {Unreachable("Zulip", &url.Error{Op: "Post", Err: dial}), true},
		"the answer was lost":   {&url.Error{Op: "Post", Err: &net.OpError{Op: "read", Err: errors.New("reset")}}, false},
		"the connector is sure": {fmt.Errorf("a reason: %w", NotSent(errors.New("no connection"))), true},
	} {
		if got := DidNotLeave(x.err); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if err := NotSent(errors.New("no connection")); err.Error() != "no connection" {
		t.Errorf("text = %q", err)
	}
}
