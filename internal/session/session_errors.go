package session

import "errors"

var ErrRejected = errors.New("snapshot rejected")
var ErrDatagramUnavailable = errors.New("datagram unavailable")
