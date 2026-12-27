package fake

import (
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

func TestContract(t *testing.T) {
	networks, _ := Defaults(time.Millisecond)
	for _, n := range networks {
		t.Run(n.Network(), func(t *testing.T) {
			t.Parallel()
			contracttest.Run(t, n, "+33600000001")
		})
	}
}
