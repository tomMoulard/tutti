package hub_test

import (
	"slices"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestLastFileOfAChat(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, withFile(alice("the plan"), "plan.pdf", "application/pdf", 9))
	receive(t, e, alice("no file"))
	receive(t, e, carol("no file"))
	files := func(r *v1.ListChatsRequest) (out []string) {
		t.Helper()
		for _, c := range Must(e.ListChats(ctx, r))(t).Chats {
			if at := c.LastFileAt; at != nil {
				out = append(out, c.Title)
				if at.AsTime().After(c.LastAt.AsTime()) {
					t.Errorf("the file of %s is after the last message", c.Title)
				}
			}
		}
		return out
	}
	if got := files(&v1.ListChatsRequest{}); got != nil {
		t.Errorf("files without a question = %v", got)
	}
	for _, all := range []bool{false, true} {
		if got := files(&v1.ListChatsRequest{Files: true, AllSpaces: all}); !slices.Equal(got, []string{"Alice"}) {
			t.Errorf("files = %v", got)
		}
	}
}
