package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// connectPhone connects the SMS of an Android phone. The name of the phone is
// the address of the account, because Android does not tell its number.
func (h *Hub) connectPhone(ctx context.Context, name string, in *tuttiv1.PhoneSmsLogin) error {
	phone := cmp.Or(strings.TrimSpace(in.Phone), "Android phone")
	if utf8.RuneCountInString(phone) > maxAccountName {
		return invalid("the name of a phone has %d characters at most", maxAccountName)
	}
	login, err := h.phoneSMS.Start(in.Secret)
	if err != nil {
		return err
	}
	stored, err := json.Marshal(login)
	if err != nil {
		return err
	}
	c := h.phoneSMS.Open(login)
	if err := h.saveLogin(ctx, c, phone, name, formLogin{phone, stored}); err != nil {
		return errors.Join(err, c.Forget(ctx))
	}
	return nil
}

// openPhone returns the connector of a saved phone, or nil for a different
// login. SMS also has the login of Google Messages.
func (h *Hub) openPhone(row db.Account) (connector.Connector, string, error) {
	if row.Network != "sms" {
		return nil, "", nil
	}
	saved, err := h.savedForm(row)
	if err != nil {
		return nil, "", err
	}
	var login phonesms.Login
	if json.Unmarshal(saved.Login, &login) != nil || login.Phone == "" {
		return nil, "", nil
	}
	return h.phoneSMS.Open(login), saved.Address, nil
}
