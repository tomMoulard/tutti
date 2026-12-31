package hub

import (
	"context"
	"os"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
)

// Install tells how a server was installed. Each field can be empty.
type Install struct {
	// Image is the Docker image.
	Image string
	// Commands get a new version by hand.
	Commands string
	// Updates is the file that deploy/update.sh changes each time it looks for
	// a new version.
	Updates string
	started time.Time
}

// GetServer implements the API.
func (h *Hub) GetServer(context.Context, *tuttiv1.GetServerRequest) (*tuttiv1.GetServerResponse, error) {
	res := &tuttiv1.GetServerResponse{StartedAt: timestamppb.New(h.install.started), Image: h.install.Image}
	if h.ownerID == FirstUser {
		res.Commands = h.install.Commands
	}
	if h.install.Updates != "" {
		res.Updates = readUpdates(h.install.Updates)
	}
	return res, nil
}

// readUpdates reads the file of the update script. Without the file, the script
// never ran.
func readUpdates(path string) *tuttiv1.AutomaticUpdates {
	res := &tuttiv1.AutomaticUpdates{}
	info, err := os.Stat(path)
	if err != nil {
		return res
	}
	res.Running = core.UpdatesRun(info.ModTime(), time.Now())
	line, _ := os.ReadFile(path) //nolint:gosec // The person who runs the server selects the file.
	if at, version, ok := core.ParseUpdate(string(line)); ok {
		res.UpdatedAt, res.Version = timestamppb.New(at), version
	}
	return res
}
