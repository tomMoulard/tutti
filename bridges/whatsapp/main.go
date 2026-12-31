// Command whatsapp connects Tutti to WhatsApp, as a linked device of a phone.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/bridges/internal/files"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	if err := bridge.Serve(context.Background(), driver{}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "whatsapp:", err)
		os.Exit(1)
	}
}

// login names the device. Its keys are in the database of the bridge.
type login struct{ Device types.JID }

type driver struct{}

func (driver) Network() string      { return "whatsapp" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

// devices opens the database with the keys.
func devices(ctx context.Context) (*sqlstore.Container, *history, error) {
	db, err := files.Database(ctx, files.Folder(), "whatsapp.db")
	if err != nil {
		return nil, nil, err
	}
	c := sqlstore.NewWithDB(db, "sqlite3", waLog.Noop)
	if err := c.Upgrade(ctx); err != nil {
		return nil, nil, err
	}
	h, err := newHistory(ctx, db)
	return c, h, err
}

// describe tells the phone what this device is. The phone reads it only at the
// login, and then sends its old messages: three months, or all that it accepts
// to send when the device asks for more.
func describe(d *waCompanionReg.DeviceProps) {
	d.Os = proto.String("Tutti") // The name in the list of the devices.
	d.RequireFullSync = proto.Bool(true)
	d.HistorySyncConfig.FullSyncDaysLimit = proto.Uint32(10 * 365)
	d.HistorySyncConfig.FullSyncSizeMbLimit = proto.Uint32(100 << 10)
	d.HistorySyncConfig.StorageQuotaMb = proto.Uint32(100 << 10)
}

func (driver) Start(ctx context.Context, fields map[string]string) (*connector.Pending, error) {
	phone := fields["phone"]
	if phone != "" && !strings.HasPrefix(phone, "+") {
		return nil, fmt.Errorf("%w: write the phone number with its country code, for example +33", connector.ErrLogin)
	}
	container, _, err := devices(ctx)
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, show func(connector.Step)) (connector.Step, error) {
		defer container.Close() //nolint:errcheck // The program ends after the login.
		describe(store.DeviceProps)
		cli := whatsmeow.NewClient(container.NewDevice(), waLog.Noop)
		// The phone sends the old messages on the next connection. The
		// connector must get them, and not this login.
		cli.DisableLoginAutoReconnect = true
		ready := make(chan struct{})
		cli.AddEventHandler(func(e any) {
			if _, ok := e.(*events.ManualLoginReconnect); ok {
				close(ready)
			}
		})
		codes, err := cli.GetQRChannel(ctx)
		if err != nil {
			return connector.Step{}, err
		}
		if err := cli.Connect(); err != nil {
			return connector.Step{}, err
		}
		defer cli.Disconnect()
		link := scan(show)
		if phone != "" {
			link = enter(ctx, cli, phone, show)
		}
		if err := pair(codes, link); err != nil {
			return connector.Step{}, err
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return connector.Step{}, ctx.Err()
		case <-time.After(15 * time.Second): // The keys are already in the database.
		}
		id := *cli.Store.ID
		return finish(ctx, container, id)
	}), nil
}

// scan shows each QR code.
func scan(show func(connector.Step)) func(qrCode string) error {
	return func(qrCode string) error {
		show(connector.Step{Kind: connector.StepScan, Text: qrCode, Help: "On your phone, open WhatsApp, then Linked devices. Scan this code."})
		return nil
	}
}

// linker is the part of the library that links a phone without a camera.
type linker interface {
	PairPhone(ctx context.Context, phone string, notify bool, kind whatsmeow.PairClientType, name string) (string, error)
}

// enter shows one code that the user enters on the phone. WhatsApp accepts the
// request for it only after the first QR code.
func enter(ctx context.Context, cli linker, phone string, show func(connector.Step)) func(qrCode string) error {
	once := sync.OnceValue(func() error {
		// WhatsApp refuses a name that is not a known browser.
		code, err := cli.PairPhone(ctx, phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
		if err != nil {
			return fmt.Errorf("WhatsApp gives no code for this number: %w", err)
		}
		show(connector.Step{Kind: connector.StepConfirm, Text: code, Help: "On your phone, open WhatsApp, then Linked devices, then Link a device, then Link with phone number instead. Enter this code there. It works for less than three minutes."})
		return nil
	})
	return func(string) error { return once() }
}

// pair gives each QR code to link, until the phone accepts one.
func pair(codes <-chan whatsmeow.QRChannelItem, link func(qrCode string) error) error {
	for item := range codes {
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			if err := link(item.Code); err != nil {
				return err
			}
		case whatsmeow.QRChannelSuccess.Event:
			return nil
		case whatsmeow.QRChannelTimeout.Event:
			return errors.New("no phone used the code in time: start again")
		case whatsmeow.QRChannelClientOutdated.Event:
			return errors.New("WhatsApp refuses this version of the bridge: update Tutti")
		case whatsmeow.QRChannelEventPasskeyRequest:
			return errors.New("WhatsApp asks for a passkey, and Tutti cannot give one yet")
		default:
			return fmt.Errorf("the phone did not link: %w", cmp.Or(item.Error, errors.New(item.Event)))
		}
	}
	return errors.New("the login stopped: start again")
}

// finish forgets the old devices of the same phone, because each login makes a
// new one. The devices of other phones are other accounts.
func finish(ctx context.Context, c *sqlstore.Container, id types.JID) (connector.Step, error) {
	all, err := c.GetAllDevices(ctx)
	if err != nil {
		return connector.Step{}, err
	}
	for _, d := range all {
		if *d.ID != id && d.ID.User == id.User {
			if err := c.DeleteDevice(ctx, d); err != nil {
				return connector.Step{}, err
			}
		}
	}
	text, err := json.Marshal(login{id})
	return connector.Step{Kind: connector.StepDone, Login: text, Address: "+" + id.User}, err
}

func (driver) Open(data json.RawMessage, _ func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	container, h, err := devices(ctx)
	if err != nil {
		return nil, err
	}
	device, err := container.GetDevice(ctx, l.Device)
	if err != nil {
		return nil, err
	}
	if device == nil {
		return nil, fmt.Errorf("%w: the phone removed this device, so link it again", connector.ErrLogin)
	}
	if err := h.use(ctx, l.Device.User); err != nil {
		return nil, err
	}
	cli := whatsmeow.NewClient(device, waLog.Noop)
	// WhatsApp repeats an event until the hub accepts it.
	cli.SynchronousAck = true
	return newConnector(client{cli}, h), nil
}
