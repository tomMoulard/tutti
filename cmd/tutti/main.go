// Command tutti calls the API of the hub and prints JSON. It reads the methods
// from the API contract, so a new method needs no change here.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
)

const usage = `Usage: tutti METHOD [field=value ...]

Examples:
  tutti ListChats
  tutti search invoice
  tutti send personId=0193 network=sms "See you soon"
  tutti SendMessage personId=0193 network=sms body="See you soon"
  tutti SendMessage personId=0193 network=sms body="Happy birthday" sendAt=2027-01-05T08:00:00Z
  tutti CreateTeam name=Trip members='[{"personId":"0193"},{"personId":"0194"}]' acceptRelay=true

"send" is SendMessage and "search" is SearchMessages. The text needs no name.
A list of texts accepts commas: networks=sms,whatsapp
TUTTI_URL is the address of the hub (default http://127.0.0.1:7800).
TUTTI_TOKEN is your session. The first two commands create the first account
and print a token:
  tutti SetUp name=Tom password="Long-password-1"
  tutti LogIn name=Tom password="Long-password-1" wantToken=true
TUTTI_UNLOCK is the token of Unlock, to see the hidden chats.
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "tutti:", err)
		os.Exit(1)
	}
}

func services() []protoreflect.ServiceDescriptor {
	return []protoreflect.ServiceDescriptor{
		tuttiv1.File_tutti_v1_tutti_proto.Services().Get(0),
		tuttiv1.File_tutti_v1_users_proto.Services().Get(0),
		tuttiv1.File_tutti_v1_fake_proto.Services().Get(0),
	}
}

func run(args []string, out io.Writer, getenv func(string) string) error {
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "--help"}, args[0]) {
		return help(out)
	}
	name, args := args[0], args[1:]
	short, isShort := shorts[name]
	if isShort {
		name = short.method
	}
	for _, service := range services() {
		m := service.Methods().ByName(protoreflect.Name(name))
		if m == nil {
			continue
		}
		if m.IsStreamingServer() {
			return fmt.Errorf("%s is a stream, use a client library", name)
		}
		if isShort {
			args = withName(m.Input(), args, short.text)
		}
		return call(m, args, out, getenv)
	}
	return fmt.Errorf("unknown method %q, see: tutti help", name)
}

// shorts are the names for a person. text is the field for the argument without
// a name.
var shorts = map[string]struct{ method, text string }{
	"send": {"SendMessage", "body"}, "search": {"SearchMessages", "query"},
}

// withName gives a name to each argument that does not start with the name of a
// field. A text can contain "=" too.
func withName(d protoreflect.MessageDescriptor, args []string, text string) []string {
	out := slices.Clone(args)
	for i, arg := range args {
		name, _, _ := strings.Cut(arg, "=")
		if d.Fields().ByJSONName(name) == nil || name == arg {
			out[i] = text + "=" + arg
		}
	}
	return out
}

func help(out io.Writer) error {
	var b strings.Builder
	b.WriteString(usage)
	for _, service := range services() {
		fmt.Fprintf(&b, "\n%s:\n", service.Name())
		for i := range service.Methods().Len() {
			m := service.Methods().Get(i)
			fields := m.Input().Fields()
			names := make([]string, fields.Len())
			for j := range names {
				names[j] = fields.Get(j).JSONName()
			}
			fmt.Fprintf(&b, "  %s %s\n", m.Name(), strings.Join(names, " "))
		}
	}
	_, err := io.WriteString(out, b.String())
	return err
}

func call(m protoreflect.MethodDescriptor, args []string, out io.Writer, getenv func(string) string) error {
	body, err := request(m.Input(), args)
	if err != nil {
		return err
	}
	base := getenv("TUTTI_URL")
	if base == "" {
		base = "http://127.0.0.1:7800"
	}
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s/%s", base, m.Parent().FullName(), m.Name()), bytes.NewReader(body)) //nolint:noctx,gosec // Ctrl+C stops the command, and the user selects the address.
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", core.CommandAgent)
	if token := getenv("TUTTI_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if token := getenv("TUTTI_UNLOCK"); token != "" {
		req.Header.Set("Tutti-Unlock", token)
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // The user selects the address.
	if err != nil {
		return fmt.Errorf("the hub does not answer: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var e struct{ Code, Message string }
		if json.Unmarshal(raw, &e) == nil && e.Message != "" {
			return fmt.Errorf("%s: %s", e.Code, e.Message)
		}
		return fmt.Errorf("%s: %s", res.Status, raw)
	}
	msg := dynamicpb.NewMessage(m.Output())
	if err := protojson.Unmarshal(raw, msg); err != nil {
		return err
	}
	// Default values stay in the output, so that a script always finds a field.
	raw, err = protojson.MarshalOptions{EmitDefaultValues: true}.Marshal(msg)
	if err != nil {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, pretty.String())
	return err
}

// request changes "field=value" arguments into checked JSON.
func request(d protoreflect.MessageDescriptor, args []string) ([]byte, error) {
	fields := map[string]json.RawMessage{}
	for _, arg := range args {
		name, value, ok := strings.Cut(arg, "=")
		if !ok {
			return nil, fmt.Errorf("%q is not field=value", arg)
		}
		f := d.Fields().ByJSONName(name)
		if f == nil {
			return nil, fmt.Errorf("%s has no field %q", d.Name(), name)
		}
		fields[name] = rawValue(f, value)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, errors.New("a value is not valid JSON")
	}
	msg := dynamicpb.NewMessage(d)
	if err := protojson.Unmarshal(raw, msg); err != nil {
		return nil, err
	}
	return raw, nil
}

func rawValue(f protoreflect.FieldDescriptor, value string) json.RawMessage {
	quote := func(v any) json.RawMessage {
		raw, _ := json.Marshal(v) // A text always has a JSON form.
		return raw
	}
	isJSON := strings.HasPrefix(value, "{") || strings.HasPrefix(value, "[")
	switch {
	case f.IsList() && !isJSON:
		return quote(strings.Split(value, ","))
	case f.IsList(), f.Kind() == protoreflect.MessageKind && isJSON:
		return json.RawMessage(value)
	case f.Kind() == protoreflect.BoolKind:
		return json.RawMessage(value)
	default: // JSON for protobuf accepts numbers, enums, and times as text.
		return quote(value)
	}
}
