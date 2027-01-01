package serverlog

import (
	"context"
	"crypto/rand"
)

// Ref is an error number: made by the server at random, easy to read aloud,
// and it grants nothing. The browser shows it beside the error message
// ("Error number 7K3M-Q9TD") and every log line of the same request carries
// it, so a user's report leads to the line.
//
// Format: two groups of four characters from Crockford's base 32 alphabet
// (0-9 and A-Z without I, L, O, U), joined by "-": 40 random bits.
type Ref string

// RefHeader carries a Ref from a trusted internal caller: a job runner, a
// second process of the same App (such as its AI service) or a peer package
// the App already authenticated. The SDK's browser server never reads it;
// only code that verified the caller passes its value to ParseRef.
const RefHeader = "X-Spl-Log-Ref"

const refAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewRef makes a fresh error number.
func NewRef() Ref {
	var b [8]byte
	_, _ = rand.Read(b[:])
	out := make([]byte, 9)
	for i, j := 0, 0; i < 9; i++ {
		if i == 4 {
			out[i] = '-'
			continue
		}
		out[i] = refAlphabet[b[j]&31]
		j++
	}
	return Ref(out)
}

// ParseRef accepts exactly the format NewRef makes (upper case, with the
// dash) and nothing else. Use it only for a value from a trusted internal
// caller; a number the browser sends is never taken.
func ParseRef(s string) (Ref, bool) {
	if len(s) != 9 || s[4] != '-' {
		return "", false
	}
	for i := 0; i < 9; i++ {
		if i != 4 && !refChar(s[i]) {
			return "", false
		}
	}
	return Ref(s), true
}

func refChar(c byte) bool {
	switch {
	case c >= '0' && c <= '9':
		return true
	case c >= 'A' && c <= 'Z':
		return c != 'I' && c != 'L' && c != 'O' && c != 'U'
	}
	return false
}

type refKey struct{}

// WithRef carries ref into work that runs outside the request: a background
// job, a call to a second process or a peer. Lines written with the returned
// context (JobFailed, Detail.Line) carry it, and RefOf returns it. An invalid
// ref is ignored.
func WithRef(ctx context.Context, ref Ref) context.Context {
	if _, ok := ParseRef(string(ref)); !ok {
		return ctx
	}
	if r := RequestOf(ctx); r != nil {
		r.Adopt(ref)
	}
	return context.WithValue(ctx, refKey{}, ref)
}

// RefOf returns the error number of the request or job behind ctx. Inside a
// request the SDK serves, the first call makes it, and the request's lines
// and its error response then carry that number; pass it on with WithRef or
// RefHeader. Outside one it is the Ref given to WithRef, else "".
func RefOf(ctx context.Context) Ref {
	if ctx == nil {
		return ""
	}
	if ref, ok := ctx.Value(refKey{}).(Ref); ok {
		return ref
	}
	if r := RequestOf(ctx); r != nil {
		return r.Ref()
	}
	return ""
}
