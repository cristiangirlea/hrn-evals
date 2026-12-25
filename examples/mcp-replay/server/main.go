// Command server is a small MCP server for trying mcpreplay: one tool, define, answers from the
// glossary.txt in its working directory. It needs only Go's standard library.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name      string `json:"name"`
		Arguments struct {
			Term string `json:"term"`
		} `json:"arguments"`
	} `json:"params"`
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var r request
		if err := json.Unmarshal(in.Bytes(), &r); err != nil {
			fmt.Fprintln(os.Stderr, "server: not JSON:", err)
			os.Exit(1)
		}
		if r.ID == nil {
			continue // a notification
		}
		reply := map[string]any{"jsonrpc": "2.0", "id": r.ID}
		switch {
		case r.Method == "initialize":
			reply["result"] = map[string]any{
				"protocolVersion": "2025-06-18",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "glossary", "version": "1"},
			}
		case r.Method == "tools/list":
			reply["result"] = map[string]any{"tools": []any{map[string]any{
				"name":        "define",
				"description": "What a term means here. An unknown term is refused with the known ones listed.",
				"inputSchema": map[string]any{
					"type": "object", "required": []string{"term"},
					"properties": map[string]any{"term": map[string]any{"type": "string"}},
				},
			}}}
		case r.Method == "tools/call" && r.Params.Name == "define":
			text, found := define(r.Params.Arguments.Term)
			reply["result"] = map[string]any{
				"content": []any{map[string]any{"type": "text", "text": text}}, "isError": !found,
			}
		default:
			reply["error"] = map[string]any{"code": -32601, "message": "unknown method or tool"}
		}
		line, err := json.Marshal(reply)
		if err != nil {
			fmt.Fprintln(os.Stderr, "server:", err)
			os.Exit(1)
		}
		fmt.Println(string(line))
	}
}

func define(term string) (string, bool) {
	data, err := os.ReadFile("glossary.txt")
	if err != nil {
		return "cannot read glossary.txt", false
	}
	var known []string
	for line := range strings.Lines(string(data)) {
		name, meaning, ok := strings.Cut(strings.TrimSpace(line), ": ")
		if ok && name == term {
			return meaning, true
		}
		if ok {
			known = append(known, name)
		}
	}
	return fmt.Sprintf("no term %q; known terms: %s", term, strings.Join(known, ", ")), false
}
