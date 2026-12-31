package mcptest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
)

// Agent calls tools like a real agent, through the endpoint and with a token.
type Agent struct {
	Endpoint http.Handler
	// Host is that of the address of the endpoint, or empty.
	Host, Token string
}

// Answer is what a tool says.
type Answer struct {
	// Raw is the whole body of the response, as the agent gets it.
	Raw []byte
	// Data is the structured answer, or nothing for an error.
	Data json.RawMessage
	// Problem is the text of an error of the tool, or empty.
	Problem string
}

// Call calls a tool. An error means that the endpoint itself refused, or broke the protocol.
func (a Agent) Call(tool string, arguments map[string]any) (Answer, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments},
	})
	if err != nil {
		return Answer{}, err
	}
	raw, err := a.post(body)
	if err != nil {
		return Answer{}, fmt.Errorf("%s: %w", tool, err)
	}
	var got struct {
		Result *struct {
			IsError bool
			Content []struct{ Text string }
			Data    json.RawMessage `json:"structuredContent"`
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Result == nil || len(got.Result.Content) != 1 {
		return Answer{}, fmt.Errorf("%s answered %.500s, %w", tool, raw, err)
	}
	answer := Answer{Raw: raw, Data: got.Result.Data}
	switch text := got.Result.Content[0].Text; {
	case got.Result.IsError:
		answer.Problem = text
	case !sameJSON([]byte(text), answer.Data):
		return Answer{}, fmt.Errorf("%s says one thing as text and another as data: %.500s", tool, raw)
	}
	return answer, nil
}

// Next returns the cursor of the next page, or nothing.
func (a Answer) Next() string {
	var page struct {
		Next string `json:"next_cursor"`
	}
	_ = json.Unmarshal(a.Data, &page) // An error of a tool has no data.
	return page.Next
}

// Tools returns the names of the tools that the agent can find, and the whole answer.
func (a Agent) Tools() (names []string, raw []byte, err error) {
	raw, err = a.post([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if err != nil {
		return nil, nil, err
	}
	var got struct {
		Result struct{ Tools []struct{ Name string } }
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		return nil, nil, err
	}
	for _, tool := range got.Result.Tools {
		names = append(names, tool.Name)
	}
	return names, raw, nil
}

func (a Agent) post(body []byte) ([]byte, error) {
	r := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body)) //nolint:noctx // It has that of the background.
	if a.Host != "" {
		r.Host = a.Host
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	r.Header.Set("Authorization", "Bearer "+a.Token)
	rec := httptest.NewRecorder()
	a.Endpoint.ServeHTTP(rec, r)
	got, err := io.ReadAll(rec.Body)
	if err == nil && rec.Code != http.StatusOK {
		err = fmt.Errorf("status %d: %.500s", rec.Code, got)
	}
	return got, err
}

// All calls a tool until there are no more pages, and puts their lists together. Each page says the tick that it is from.
func (a Agent) All(tool string, arguments map[string]any) (whole map[string]any, pages []Answer, err error) {
	whole = map[string]any{}
	arguments = merge(arguments, nil)
	for {
		page, err := a.Call(tool, arguments)
		if err != nil {
			return nil, nil, err
		}
		if page.Problem != "" {
			return nil, nil, fmt.Errorf("%s: %s", tool, page.Problem)
		}
		pages = append(pages, page)
		fields, err := decode(page.Data)
		if err != nil {
			return nil, nil, err
		}
		next := fields["next_cursor"]
		delete(fields, "next_cursor")
		for name, value := range fields {
			list, isList := value.([]any)
			before, _ := whole[name].([]any)
			switch {
			case isList:
				whole[name] = append(before, list...)
			case whole[name] == nil:
				whole[name] = value
			case name != "tick" && name != "nation" && name != "topic":
				return nil, nil, fmt.Errorf("%s says %s on two pages", tool, name)
			}
		}
		if next == nil {
			return whole, pages, nil
		}
		if len(pages) > 1000 {
			return nil, nil, fmt.Errorf("%s has pages without end", tool)
		}
		arguments["cursor"] = next
	}
}

func merge(a, b map[string]any) map[string]any {
	both := map[string]any{}
	for _, m := range []map[string]any{a, b} {
		for name, value := range m {
			both[name] = value
		}
	}
	return both
}

// decode reads an object and keeps numbers as they are written.
func decode(data []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var fields map[string]any
	if err := d.Decode(&fields); err != nil {
		return nil, fmt.Errorf("%.200s: %w", data, err)
	}
	return fields, nil
}

func sameJSON(a, b []byte) bool {
	x, errX := decode(a)
	y, errY := decode(b)
	return errX == nil && errY == nil && text(x) == text(y)
}

func text(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err) // It came from JSON.
	}
	return string(data)
}
