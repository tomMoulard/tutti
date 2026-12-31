package hub

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
)

const maxLogLines = 500

// LogBook is a log that also keeps its last lines in memory, without the text of
// a message.
type LogBook struct {
	slog.Handler

	pages  *logPages
	prefix string // The values that each line of this log has.
}

type logPages struct {
	mu    sync.Mutex
	lines []*tuttiv1.LogLine
}

// NewLogBook keeps the last lines of a log.
func NewLogBook(log slog.Handler) *LogBook { return &LogBook{Handler: log, pages: &logPages{}} }

// Handle implements slog.Handler.
func (b *LogBook) Handle(ctx context.Context, r slog.Record) error {
	var line strings.Builder
	line.WriteString(r.Message + b.prefix)
	r.Attrs(func(a slog.Attr) bool {
		line.WriteString(logValue(a))
		return true
	})
	b.pages.add(&tuttiv1.LogLine{At: timestamppb.New(r.Time), Level: r.Level.String(), Text: core.SafeLine(line.String())})
	return b.Handler.Handle(ctx, r)
}

func logValue(a slog.Attr) string { return fmt.Sprintf(", %s: %v", a.Key, a.Value) }

// WithAttrs implements slog.Handler.
func (b *LogBook) WithAttrs(attrs []slog.Attr) slog.Handler {
	prefix := b.prefix
	for _, a := range attrs {
		prefix += logValue(a)
	}
	return &LogBook{b.Handler.WithAttrs(attrs), b.pages, prefix}
}

// WithGroup implements slog.Handler. The lines in memory do not show the group.
func (b *LogBook) WithGroup(name string) slog.Handler {
	return &LogBook{b.Handler.WithGroup(name), b.pages, b.prefix}
}

func (p *logPages) add(line *tuttiv1.LogLine) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.lines) == maxLogLines {
		p.lines = slices.Delete(p.lines, 0, 1)
	}
	p.lines = append(p.lines, line)
}

func (p *logPages) newest() []*tuttiv1.LogLine {
	p.mu.Lock()
	defer p.mu.Unlock()
	lines := slices.Clone(p.lines)
	slices.Reverse(lines)
	return lines
}

// ListLogs implements the API.
func (h *Hub) ListLogs(context.Context, *tuttiv1.ListLogsRequest) (*tuttiv1.ListLogsResponse, error) {
	if h.logs == nil {
		return nil, forbidden("only the first user of this server can read its log")
	}
	return &tuttiv1.ListLogsResponse{Lines: h.logs.pages.newest()}, nil
}
