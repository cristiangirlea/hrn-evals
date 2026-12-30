package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"time"
)

// askedProtocol is the MCP revision this client asks for; protocols are those it accepts back.
const askedProtocol = "2025-06-18"

var protocols = []string{"2025-11-25", askedProtocol, "2025-03-26", "2024-11-05"}

const (
	maxMessage = 16 << 20
	closeGrace = 5 * time.Second
	maxUnsent  = 1000
)

// client is a small MCP client over stdio: one request at a time, and no capability offered, so a
// server cannot get a model call, a question or a file listing out of it.
type client struct {
	cmd     *exec.Cmd
	ctx     context.Context
	cancel  context.CancelFunc
	stderr  tail
	lines   chan line
	outbox  chan []byte
	unsent  [][]byte // what the server has not taken yet, oldest first
	broken  chan error
	timeout time.Duration
	nextID  int
	server  server
	// modelCalls counts sampling requests, the way a server asks its client to run a model.
	modelCalls int
}

type line struct {
	message map[string]any
	err     error
}

func startClient(ctx context.Context, w *workspace, args []string, timeout time.Duration) (*client, error) {
	ctx, cancel := context.WithCancel(ctx)
	c := &client{cmd: w.command(ctx, args), ctx: ctx, cancel: cancel, timeout: timeout,
		lines: make(chan line), outbox: make(chan []byte), broken: make(chan error, 1)}
	c.cmd.Stderr = &c.stderr
	stdin, err := c.cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := c.cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := c.cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("cannot start the server: %w", err)
	}
	go c.read(stdout)
	go c.write(stdin)
	if err := c.handshake(); err != nil {
		return nil, c.fail("handshake", err)
	}
	return c, nil
}

// fail stops the server and explains err with the end of its stderr, which is safe to read only
// once the process is gone.
func (c *client) fail(doing string, err error) error {
	c.close()
	return fmt.Errorf("%s: %w%s", doing, err, &c.stderr)
}

func (c *client) handshake() error {
	reply, err := c.request("initialize", map[string]any{
		"protocolVersion": askedProtocol,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "mcpreplay", "version": fmt.Sprint(version)},
	})
	if err != nil {
		return err
	}
	result, ok := reply["result"].(map[string]any)
	if !ok {
		return fmt.Errorf("the server refused initialize: %s", short(compact(reply["error"])))
	}
	if p, _ := result["protocolVersion"].(string); !slices.Contains(protocols, p) {
		return fmt.Errorf("the server speaks MCP %q; this client speaks %q", p, protocols)
	}
	if info, ok := result["serverInfo"].(map[string]any); ok {
		c.server.Name, _ = info["name"].(string)
		c.server.Version, _ = info["version"].(string)
	}
	c.send(map[string]any{"method": "notifications/initialized"})
	return nil
}

// callTool returns the outcome and the raw answer: a result object, or a JSON-RPC error object.
func (c *client) callTool(tool string, args any) (string, map[string]any, error) {
	reply, err := c.request("tools/call", map[string]any{"name": tool, "arguments": args})
	if err != nil {
		return "", nil, err
	}
	if e, ok := reply["error"].(map[string]any); ok {
		return outcomeRPCError, e, nil
	}
	result, ok := reply["result"].(map[string]any)
	if !ok {
		return "", nil, errors.New("the answer has neither a result nor an error object")
	}
	if err := checkResult(result); err != nil {
		return "", nil, err
	}
	if failed, _ := result["isError"].(bool); failed {
		return outcomeToolError, result, nil
	}
	return outcomeOK, result, nil
}

// checkResult refuses what would look like another answer once normalized: a list as text looks like
// split lines, and an isError that is not a boolean like none.
func checkResult(result map[string]any) error {
	if v, there := result["isError"]; there {
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("malformed answer: /isError is not a boolean: %s", short(compact(v)))
		}
	}
	items, _ := result["content"].([]any)
	for i, item := range items {
		m, _ := item.(map[string]any)
		resource, _ := m["resource"].(map[string]any)
		for where, holder := range map[string]map[string]any{"": m, "/resource": resource} {
			if v, there := holder["text"]; there {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("malformed answer: /content/%d%s/text is not a string: %s", i, where, short(compact(v)))
				}
			}
		}
	}
	return nil
}

// send queues a message. request hands the queue to write, so a server that has stopped reading
// blocks neither the answers nor the timeout.
func (c *client) send(message map[string]any) {
	message["jsonrpc"] = "2.0"
	c.unsent = append(c.unsent, append(encodeJSON(message, ""), '\n'))
}

func (c *client) write(stdin io.WriteCloser) {
	defer stdin.Close()
	for message := range c.outbox {
		if _, err := stdin.Write(message); err != nil {
			c.broken <- err
			return
		}
	}
}

func (c *client) request(method string, params any) (map[string]any, error) {
	c.nextID++
	id := fmt.Sprint(c.nextID)
	timer := time.NewTimer(c.timeout)
	defer timer.Stop()
	c.send(map[string]any{"id": c.nextID, "method": method, "params": params})
	for {
		var outbox chan []byte
		var next []byte
		if len(c.unsent) > 0 {
			outbox, next = c.outbox, c.unsent[0]
		}
		select {
		case outbox <- next:
			c.unsent = c.unsent[1:]
		case err := <-c.broken:
			return nil, c.brokenPipe(err)
		case l := <-c.lines:
			if l.err != nil {
				return nil, l.err
			}
			name, isCall := l.message["method"].(string)
			rawID, hasID := l.message["id"]
			switch {
			case isCall && hasID:
				if len(c.unsent) >= maxUnsent {
					return nil, fmt.Errorf("the server sent requests without reading the replies; %d are waiting", len(c.unsent))
				}
				c.refuse(name, rawID)
			case isCall: // a notification; progress and logs are not part of an answer
			case hasID && compact(rawID) == id:
				return l.message, nil
			default:
				return nil, fmt.Errorf("an answer with id %s, which nothing asked for", short(compact(rawID)))
			}
		case <-timer.C:
			return nil, fmt.Errorf("no answer to %s within %s", method, c.timeout)
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		}
	}
}

// brokenPipe prefers what the read side saw, which usually says why the pipe broke.
func (c *client) brokenPipe(err error) error {
	select {
	case l := <-c.lines:
		if l.err != nil {
			return l.err
		}
	case <-time.After(time.Second):
	}
	return err
}

const samplingMethod = "sampling/createMessage"

func (c *client) refuse(method string, id any) {
	switch method {
	case "ping":
		c.send(map[string]any{"id": id, "result": map[string]any{}})
		return
	case samplingMethod:
		c.modelCalls++
	}
	c.send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "a replay does not answer " + method}})
}

// read delivers every message and then one error, and closes lines.
func (c *client) read(r io.Reader) {
	defer close(c.lines)
	deliver := func(l line) bool {
		select {
		case c.lines <- l:
			return l.err == nil
		case <-c.ctx.Done():
			return false
		}
	}
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 64<<10), maxMessage)
	for scan.Scan() {
		if len(scan.Bytes()) == 0 {
			continue
		}
		v, err := parseJSON(scan.Bytes())
		message, ok := v.(map[string]any)
		if err == nil && (!ok || message["jsonrpc"] != "2.0") {
			err = errors.New("not a JSON-RPC 2.0 object")
		}
		if err != nil {
			deliver(line{err: fmt.Errorf("stdout holds something other than an MCP message (%w): %s", err, short(scan.Text()))})
			return
		}
		if !deliver(line{message: message}) {
			return
		}
	}
	err := scan.Err()
	if err == nil {
		err = errors.New("the server closed the connection")
	}
	deliver(line{err: err})
}

// close ends the session as a host does, by closing stdin, and stops a server that stays. It reads
// on until then, since a server can still ask for a model after its last answer.
func (c *client) close() {
	defer c.cancel()
	close(c.outbox)
	timer := time.AfterFunc(closeGrace, c.cancel)
	defer timer.Stop()
	for open := true; open; {
		select {
		case l, ok := <-c.lines:
			open = ok
			if l.message["method"] == samplingMethod && l.message["id"] != nil {
				c.modelCalls++
			}
		case <-c.ctx.Done(): // a child of the server can hold stdout open for longer
			open = false
		}
	}
	// Its exit code after the last answer says nothing about the answers.
	_ = c.cmd.Wait()
}
