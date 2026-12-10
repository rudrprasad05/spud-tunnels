package helper

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Caller is how the agent talks to the helper. Tests use fakes.
type Caller interface {
	Call(ctx context.Context, op string, params, result any) error
	Available() bool
}

type Client struct{ Socket string }

func NewClient(socket string) *Client {
	if socket == "" {
		socket = os.Getenv("SPUDSHELL_HELPER_SOCKET")
	}
	if socket == "" {
		socket = DefaultSocket
	}
	return &Client{Socket: socket}
}

var ErrUnavailable = errors.New("the privileged helper is not running")

func (c *Client) Available() bool {
	conn, err := net.DialTimeout("unix", c.Socket, time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// Call performs one request on a fresh connection (hello, then the request).
func (c *Client) Call(ctx context.Context, op string, params, result any) error {
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return ErrUnavailable
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	} else {
		conn.SetDeadline(time.Now().Add(60 * time.Second))
	}
	enc := json.NewEncoder(conn)
	r := bufio.NewReaderSize(conn, 1<<20)
	if err := enc.Encode(Hello{Hello: ProtocolVersion}); err != nil {
		return err
	}
	line, err := r.ReadBytes('\n')
	if err != nil {
		return ErrUnavailable
	}
	var h Hello
	if json.Unmarshal(line, &h) != nil || h.Hello != ProtocolVersion {
		return fmt.Errorf("helper protocol mismatch")
	}
	var raw json.RawMessage
	if params != nil {
		raw, _ = json.Marshal(params)
	}
	if err := enc.Encode(Request{Op: op, Params: raw}); err != nil {
		return err
	}
	line, err = r.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("helper closed the connection")
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	if result != nil {
		return json.Unmarshal(resp.Result, result)
	}
	return nil
}
