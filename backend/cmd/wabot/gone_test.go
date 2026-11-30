package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"

	"go.mau.fi/whatsmeow"
)

func TestGoneRequiresMembershipSignal(t *testing.T) {
	for _, err := range []error{nil, context.DeadlineExceeded, context.Canceled, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, errors.New("HTTP 503"), whatsmeow.ErrGroupNotFound, whatsmeow.ErrIQNotFound, whatsmeow.ErrIQGone, &whatsmeow.IQError{Code: 500, Text: "internal-server-error"}, &whatsmeow.IQError{Code: 408, Text: "timeout"}} {
		if isGoneErr(fmt.Errorf("temporary: %w", err)) {
			t.Errorf("temporary failure marked group gone: %v", err)
		}
	}
	for _, err := range []error{whatsmeow.ErrNotInGroup, whatsmeow.ErrIQForbidden, &whatsmeow.IQError{Code: 403, Text: "not-a-participant"}} {
		if !isGoneErr(fmt.Errorf("wrapped: %w", err)) {
			t.Errorf("membership failure missed: %v", err)
		}
	}
}
