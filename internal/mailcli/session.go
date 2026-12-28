package mailcli

import "errors"

var (
	ErrBusy        = errors.New("OmniMail data directory is in use")
	ErrUnavailable = errors.New("OmniMail desktop session is unavailable")
)
