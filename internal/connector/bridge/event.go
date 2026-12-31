package bridge

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/tomMoulard/tutti/internal/connector"
)

// message is an event with its type, because JSON does not keep it.
type message struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

var eventTypes = func() map[string]reflect.Type {
	types := map[string]reflect.Type{}
	for _, e := range []connector.Event{
		connector.Connected{},
		connector.MessageReceived{},
		connector.MessageEdited{},
		connector.MessageDeleted{},
		connector.ReactionChanged{},
		connector.ReactionsCounted{},
		connector.MessagesArrived{},
		connector.MessagesRead{},
		connector.Typing{},
		connector.CallReceived{},
		connector.CallChanged{},
		connector.PhotoChanged{},
		connector.TimerChanged{},
		connector.BlocksChanged{},
		connector.PresenceChanged{},
		connector.PositionChanged{},
		connector.CardAnswered{},
		connector.CardCounted{},
	} {
		types[reflect.TypeOf(e).Name()] = reflect.TypeOf(e)
	}
	return types
}()

func encodeEvent(e connector.Event) (message, error) {
	data, err := json.Marshal(e)
	return message{reflect.TypeOf(e).Name(), data}, err
}

func decodeEvent(m message) (connector.Event, error) {
	t, ok := eventTypes[m.Type]
	if !ok {
		return nil, fmt.Errorf("unknown event %q", m.Type)
	}
	v := reflect.New(t)
	if err := json.Unmarshal(m.Data, v.Interface()); err != nil {
		return nil, err
	}
	e, _ := v.Elem().Interface().(connector.Event) // Each type of the list is an event.
	return e, nil
}
