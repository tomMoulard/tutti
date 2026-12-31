package hub

import (
	"context"
	"os"
	"path/filepath"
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
	// Updates is the folder where deploy/update.sh writes. The time of the file
	// "looked" is the last look for a new version by cron, and the file "update"
	// has the last update.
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

// readUpdates reads the files of the update script. Without a file, its event
// never occurred.
func readUpdates(folder string) *tuttiv1.AutomaticUpdates {
	res := &tuttiv1.AutomaticUpdates{}
	if looked, err := os.Stat(filepath.Join(folder, "looked")); err == nil {
		res.Running = core.UpdatesRun(looked.ModTime(), time.Now())
	}
	line, _ := os.ReadFile(filepath.Join(folder, "update")) //nolint:gosec // The person who runs the server selects the file.
	if at, version, ok := core.ParseUpdate(string(line)); ok {
		res.UpdatedAt, res.Version = timestamppb.New(at), version
	}
	return res
}
