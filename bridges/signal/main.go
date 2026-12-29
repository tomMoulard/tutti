// Command signal connects Tutti to Signal, as a linked device of a phone. It
// operates signal-cli, which is a separate program.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tomMoulard/tutti/bridges/internal/files"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "signal:", err)
		os.Exit(1)
	}
}

// serve operates the bridge until the hub closes in. Then it waits for the last
// events of signal-cli, so that the next start has them.
func serve(ctx context.Context, in io.Reader, out io.Writer) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	d := &driver{program: filepath.Join(filepath.Dir(self), "signal-cli", "bin", "signal-cli"), data: files.Folder()}
	defer d.running.Wait()
	return bridge.Serve(ctx, d, in, out)
}

// login names the account, and the folder with the keys of the device.
type login struct{ Account, Folder string }

// driver keeps one folder for each account. It holds the database of the
// bridge, and one folder with the keys of the device.
type driver struct {
	program, data string
	running       sync.WaitGroup
}

func (*driver) Network() string      { return "signal" }
func (*driver) Form() connector.Form { return connector.Form{} } // The hub has it.

func (d *driver) Start(context.Context, map[string]string) (*connector.Pending, error) {
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		// A login that does not end leaves no keys.
		folder, err := os.MkdirTemp(d.data, "link-")
		if err != nil {
			return connector.Step{}, err
		}
		defer os.RemoveAll(folder) //nolint:errcheck // Its content is in the final folder, or it is not useful.
		number, account, err := d.link(ctx, folder, show)
		if err != nil {
			return connector.Step{}, err
		}
		l := login{account, "keys-" + strings.TrimPrefix(filepath.Base(folder), "link-")}
		if err := os.MkdirAll(filepath.Join(d.data, account), 0o700); err != nil {
			return connector.Step{}, err
		}
		if err := os.Rename(folder, filepath.Join(d.data, account, l.Folder)); err != nil {
			return connector.Step{}, err
		}
		text, err := json.Marshal(l)
		return connector.Step{Kind: connector.StepDone, Login: text, Address: cmp.Or(number, account)}, err
	}), nil
}

// link shows codes until the phone accepts one. When it returns, signal-cli does
// not use the folder.
func (d *driver) link(ctx context.Context, folder string, show func(connector.Step)) (number, account string, err error) {
	ctx, stop := context.WithCancel(ctx)
	// The connector must get the first events, and not this login.
	p, err := launch(ctx, d.program, func([]byte) error { return nil }, "--config", folder, "jsonRpc", "--receive-mode=manual")
	if err != nil {
		stop()
		return "", "", err
	}
	defer func() { stop(); <-p.ended }()
	for range 10 { // A code is good for two minutes at most.
		var code struct{ DeviceLinkURI string }
		if err := p.call(ctx, "startLink", nil, &code); err != nil {
			return "", "", err
		}
		show(connector.Step{Kind: connector.StepScan, Text: code.DeviceLinkURI})
		var done struct{ Number, ACI string }
		// The phone shows this name in the list of its devices.
		err := p.call(ctx, "finishLink", map[string]any{"deviceLinkUri": code.DeviceLinkURI, "deviceName": "Tutti"}, &done)
		if err == nil {
			id, err := uuid.Parse(done.ACI) // It becomes the name of a folder.
			return done.Number, id.String(), err
		}
		if !strings.Contains(err.Error(), "timed out") && !strings.Contains(err.Error(), "Failed to receive provisioning message") {
			return "", "", err
		}
	}
	return "", "", errors.New("no phone scanned the code: start again")
}

func (d *driver) Open(data json.RawMessage, _ func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	home := filepath.Join(d.data, l.Account)
	keys := filepath.Join(home, l.Folder)
	if _, err := os.Stat(keys); err != nil {
		return nil, fmt.Errorf("%w: the keys of this device are not on this computer, so link it again", connector.ErrLogin)
	}
	// Each login makes a new device. The old one stopped before this call.
	old, err := filepath.Glob(filepath.Join(home, "keys-*"))
	if err != nil {
		return nil, err
	}
	for _, folder := range old {
		if folder != keys {
			if err := os.RemoveAll(folder); err != nil {
				return nil, err
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := openStore(ctx, home)
	if err != nil {
		return nil, err
	}
	return newConnector(l.Account, s, func(ctx context.Context, receive func([]byte) error) (cli, error) {
		p, err := launch(ctx, d.program, receive, "--config", keys, "-a", l.Account, "jsonRpc", "--ignore-stories", "--ignore-avatars")
		if err != nil {
			return nil, err
		}
		d.running.Go(func() { <-p.ended })
		return p, nil
	}), nil
}

// Forget removes the keys and the messages of an account from this computer.
func (d *driver) Forget(data json.RawMessage) error {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return err
	}
	if _, err := uuid.Parse(l.Account); err != nil {
		return err // An empty name is the folder of all the accounts.
	}
	return os.RemoveAll(filepath.Join(d.data, l.Account))
}
