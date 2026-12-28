package channels

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type pushResponse struct {
	status int
	body   string
}

func (r pushResponse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}

func TestPushPlusDistinguishesRejectionFromLostReply(t *testing.T) {
	for _, tc := range []struct {
		status  int
		body    string
		want    error
		unknown bool
	}{
		{200, `{"code":200}`, nil, false},
		{200, `{"code":500}`, ErrPushRejected, false},
		{429, "", ErrPushRejected, false},
		{400, "", ErrPushInvalid, false},
		{502, "", nil, true},
		{200, "truncated", nil, true},
		{200, "{}", nil, true},
	} {
		p := PushPlus{client: &http.Client{Transport: pushResponse{tc.status, tc.body}}}
		err := p.Send("test", "test", "test")
		if tc.unknown {
			if err == nil || errors.Is(err, ErrPushRejected) || errors.Is(err, ErrPushInvalid) {
				t.Errorf("unexpected confirmation: %v", err)
			}
		} else if !errors.Is(err, tc.want) {
			t.Errorf("%d %s: %v", tc.status, tc.body, err)
		}
	}
}
