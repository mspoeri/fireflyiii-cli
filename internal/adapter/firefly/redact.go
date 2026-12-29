package firefly

import (
	"errors"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	// cronTokenArg is the only path argument of the API that is a secret.
	cronTokenArg = "cliToken"
	cronMask     = "[cron token]"
	tokenMask    = "[token]"
)

// argMask returns the text that replaces the value of a path argument wherever it is shown, or an empty string if the
// value is no secret.
func argMask(name string) string {
	if name == cronTokenArg {
		return cronMask
	}

	return ""
}

// redactor removes the access token and the cron token of a request from texts, in case a server or proxy echoes the
// request.
type redactor struct {
	replacer *strings.Replacer
}

func newRedactor(token string, meta *operationMeta, args []string) *redactor {
	masks := map[string]string{}
	add := func(secret, mask string) {
		if secret == "" { // the mask would go between all characters
			return
		}
		// An error of net/http quotes the answer, which writes some characters in another way.
		quoted := strconv.Quote(secret)
		masks[secret], masks[quoted[1:len(quoted)-1]] = mask, mask
	}
	add(token, tokenMask)
	for i, arg := range meta.Args {
		if mask := argMask(arg.Name); mask != "" {
			add(args[i], mask)
			add(url.PathEscape(args[i]), mask)
		}
	}
	// The longest first: a secret that starts with another one must not keep its rest.
	secrets := slices.SortedFunc(maps.Keys(masks), func(x, y string) int { return len(y) - len(x) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, secret := range secrets {
		pairs = append(pairs, secret, masks[secret])
	}

	return &redactor{replacer: strings.NewReplacer(pairs...)}
}

// response redacts the texts of an error answer. It works on the decoded texts, because JSON can write the same token
// in several ways.
func (r *redactor) response(respErr *port.ResponseError) {
	respErr.Message = r.replacer.Replace(respErr.Message)
	if respErr.Fields == nil {
		return
	}
	fields := make(map[string][]string, len(respErr.Fields))
	for name, messages := range respErr.Fields {
		redacted := make([]string, 0, len(messages))
		for _, message := range messages {
			redacted = append(redacted, r.replacer.Replace(message))
		}
		fields[r.replacer.Replace(name)] = redacted
	}
	respErr.Fields = fields
}

// transport redacts an error of net/http, which can quote the answer. It also drops the URL that net/http puts into its
// errors: the URL can hold a password or, for the cron operation, a token. An error without a secret stays as it is.
func (r *redactor) transport(err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}
	text := err.Error()
	redacted := r.replacer.Replace(text)
	if redacted == text {
		return err
	}

	return &redactedError{text: redacted, err: err}
}

// redactedError has another text than err and matches the same errors.
type redactedError struct {
	text string
	err  error
}

func (e *redactedError) Error() string { return e.text }

func (e *redactedError) Unwrap() error { return e.err }
