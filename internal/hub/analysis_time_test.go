package hub_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestAnalysisHasTheTimeOfTheUser(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var prompt atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		prompt.Store(string(data))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"At six."}}]}`))
	}))
	defer server.Close()
	receive(t, e, alice("I arrive at six"))
	person := personOf(t, e, "Alice")
	setLLM(t, e, server.URL, "")
	// The server is in one zone, and the user in the one of Kiritimati.
	const zone = "Pacific/Kiritimati"
	Must(e.SetTimeZone(ctx, &v1.SetTimeZoneRequest{TimeZone: zone}))(t)
	loc := Must(time.LoadLocation(zone))(t)
	Must(e.AnalyzeChat(ctx, &v1.AnalyzeChatRequest{Target: &v1.AnalyzeChatRequest_PersonId{PersonId: person}}))(t)
	want := "[" + last(t, e, person).SentAt.AsTime().In(loc).Format("2006-01-02 15:04")
	if p := prompt.Load().(string); !strings.Contains(p, want) {
		t.Errorf("the prompt has no %q: %s", want, p)
	}
}
