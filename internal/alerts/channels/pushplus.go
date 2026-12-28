package channels

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const pushPlusURL = "https://www.pushplus.plus/send"

// Only retry when the request was not accepted. A timeout after sending
// may mean that PushPlus accepted the notification but lost the reply.
var ErrPushRejected = errors.New("pushplus rejected request")
var ErrPushInvalid = errors.New("invalid pushplus request")

// PushPlus sends WeChat notifications via PushPlus one-to-one API.
type PushPlus struct {
	client *http.Client
}

func NewPushPlus() *PushPlus {
	return &PushPlus{client: &http.Client{Timeout: 15 * time.Second}}
}

type pushPlusReq struct {
	Token   string `json:"token"`
	Title   string `json:"title"`
	Content string `json:"content"`
}

type pushPlusResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

func (p *PushPlus) Send(token, title, content string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("%w: empty token", ErrPushInvalid)
	}
	body, err := json.Marshal(pushPlusReq{Token: token, Title: title, Content: content})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, pushPlusURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return fmt.Errorf("%w: dial failed", ErrPushRejected)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrPushRejected
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		return fmt.Errorf("%w: http %d", ErrPushInvalid, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("pushplus http %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var out pushPlusResp
	if err != nil || json.Unmarshal(raw, &out) != nil || out.Code == 0 {
		return errors.New("pushplus response incomplete")
	}
	if out.Code != 200 {
		return fmt.Errorf("%w: code %d", ErrPushRejected, out.Code)
	}
	return nil
}
