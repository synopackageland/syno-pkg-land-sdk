package dsm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/dsmverify"
)

func TestNativeVerificationPreservesTransientEvidence(t *testing.T) {
	for _, cause := range []error{syscall.EAGAIN, syscall.ECONNRESET, context.DeadlineExceeded, exec.ErrWaitDelay} {
		_, err := parseNativeRole(nil, cause)
		if !errors.Is(err, cause) || !errors.Is(err, errNativeRole) || dsmverify.Class(err) == "" {
			t.Errorf("lost cause %v: %v", cause, err)
		}
	}
	for _, out := range []string{"", "0", "1"} {
		_, err := parseNativeRole([]byte(out), nil)
		if !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("truncated %q: %v", out, err)
		}
	}
	_, err := parseNativeRole([]byte("invalid"), nil)
	if dsmverify.Class(err) != "" {
		t.Fatal("invalid protocol was transient")
	}
}

type bridgeExitStatus int

func (e bridgeExitStatus) Error() string { return fmt.Sprintf("exit status %d", e) }
func (e bridgeExitStatus) ExitCode() int { return int(e) }

func TestNativeVerificationClassifiesNoDecision(t *testing.T) {
	for _, unavailable := range []error{errNativeRole, errNativeAppPriv} {
		cause := bridgeExitStatus(2)
		allowed, err := parseNativeBit(nil, cause, unavailable)
		if allowed || !errors.Is(err, cause) || !errors.Is(err, unavailable) || dsmverify.Class(err) != "bridge_unavailable" {
			t.Fatalf("bridge failure: allowed=%v err=%v", allowed, err)
		}
		allowed, err = parseNativeBit([]byte("0\n"), nil, unavailable)
		if allowed || err != nil {
			t.Fatalf("bridge denial: allowed=%v err=%v", allowed, err)
		}
	}
}

func TestAuthenticateTimeoutIsNotNoSession(t *testing.T) {
	a := newTestAuth(t, &fakeRunner{})
	a.run = func(ctx context.Context, _ string, _ []string) ([]byte, error) {
		<-ctx.Done()
		return nil, &exitError{}
	}
	a.Timeout = 0
	_, err := a.Authenticate(sessionRequest())
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, api.ErrNoSession) || dsmverify.Stage(err, "") != "authenticate_cgi" {
		t.Fatalf("timeout treated as session denial: %v", err)
	}
}
