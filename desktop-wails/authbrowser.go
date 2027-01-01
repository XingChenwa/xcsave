package main

import (
	"errors"
	"time"
)

// A broken OS URL handler must not prevent the UI from receiving the code.
func tryAuthBrowser(open func(string) error, target string) bool {
	if open == nil {
		return false
	}
	done := make(chan error, 1)
	go func() {
		defer func() {
			if recover() != nil {
				done <- errors.New("Browser handler failed")
			}
		}()
		done <- open(target)
	}()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(time.Second):
		return false
	}
}
func pendingAuthInfo(p *garlicPending) GarlicAuthStart {
	if p == nil {
		return GarlicAuthStart{}
	}
	return GarlicAuthStart{VerificationURL: p.VerificationURL, UserCode: p.UserCode, Interval: p.Interval, ExpiresAt: p.ExpiresAt}
}
