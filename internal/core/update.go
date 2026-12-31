package core

import (
	"strings"
	"time"
)

// updateLate is the time without a look for a new version after which the
// automatic updates do not run. The server looks each five minutes, but an
// update needs some minutes too.
const updateLate = 30 * time.Minute

// UpdatesRun tells if the server still looks for new versions by itself.
func UpdatesRun(looked, now time.Time) bool { return now.Sub(looked) < updateLate }

// ParseUpdate reads the line that deploy/update.sh writes after an update: the
// time and the version. The line is empty before the first update.
func ParseUpdate(line string) (at time.Time, version string, ok bool) {
	parts := strings.Fields(line)
	if len(parts) != 2 {
		return time.Time{}, "", false
	}
	at, err := time.Parse(time.RFC3339, parts[0])
	return at, parts[1], err == nil
}
