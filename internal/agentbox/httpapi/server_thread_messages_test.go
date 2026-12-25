package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"agentbox/internal/agentbox/db"
)

func TestOnlyNewMessagesOverHTTPAndMCP(t *testing.T) {
	repo := &db.MemoryRepository{}
	server := errorTestServer(t, repo, repo)
	type message struct {
		Body     string `json:"body"`
		Position int64  `json:"position"`
	}
	decode := func(body []byte, target any) {
		t.Helper()
		if err := json.Unmarshal(body, target); err != nil {
			t.Fatalf("%v: %s", err, body)
		}
	}
	get := func(path string, target any) {
		t.Helper()
		response := sendJSON(server, http.MethodGet, path, "")
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, response.Code, response.Body.String())
		}
		decode(response.Body.Bytes(), target)
	}
	positions := func(messages []message) []int64 {
		found := []int64{}
		for _, message := range messages {
			found = append(found, message.Position)
		}
		return found
	}
	upTo := func(first int64, last int64) []int64 {
		wanted := []int64{}
		for position := first; position <= last; position++ {
			wanted = append(wanted, position)
		}
		return wanted
	}

	var created struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		Message message `json:"message"`
	}
	decode(sendJSON(server, http.MethodPost, "/api/threads", `{"title":"Long","initial_message":"post"}`).Body.Bytes(), &created)
	if created.Message.Position != 1 {
		t.Fatalf("first message position = %d", created.Message.Position)
	}
	thread := "/api/threads/" + created.Thread.ID
	for position := int64(2); position <= 120; position++ {
		var posted struct {
			Message message `json:"message"`
		}
		decode(sendJSON(server, http.MethodPost, thread+"/messages", `{"body":"post"}`).Body.Bytes(), &posted)
		if posted.Message.Position != position {
			t.Fatalf("post %d returned position %d", position, posted.Message.Position)
		}
	}

	for _, test := range []struct {
		query     string
		arguments string
		want      []int64
		more      bool
		next      int64
	}{
		{"?after=118", `,"after":118`, upTo(119, 120), false, 120},
		{"?after=120", `,"after":120`, upTo(1, 0), false, 120},
		{"?after=118&limit=1", `,"after":118,"limit":1`, upTo(119, 119), true, 119},
		{"?after=0", `,"after":0`, upTo(1, 50), true, 50},
		{"?limit=100", `,"limit":100`, upTo(1, 100), true, 100},
		{"?after=10&limit=500", `,"after":10,"limit":500`, upTo(11, 110), true, 110},
	} {
		var page struct {
			Messages  []message `json:"messages"`
			HasMore   *bool     `json:"has_more"`
			NextAfter *int64    `json:"next_after"`
		}
		get(thread+"/messages"+test.query, &page)
		if !slices.Equal(positions(page.Messages), test.want) || page.HasMore == nil || *page.HasMore != test.more || page.NextAfter == nil || *page.NextAfter != test.next {
			t.Fatalf("REST %s = %+v", test.query, page)
		}

		var called struct {
			Result struct {
				IsError           bool `json:"isError"`
				StructuredContent struct {
					Thread struct {
						ID       string    `json:"id"`
						Title    string    `json:"title"`
						Messages []message `json:"messages"`
					} `json:"thread"`
					HasMore   *bool  `json:"has_more"`
					NextAfter *int64 `json:"next_after"`
				} `json:"structuredContent"`
			} `json:"result"`
		}
		decode(callTool(server, "get_thread", `{"thread_id":"`+created.Thread.ID+`"`+test.arguments+`}`).Body.Bytes(), &called)
		read := called.Result.StructuredContent
		if called.Result.IsError || read.Thread.ID != created.Thread.ID || read.Thread.Title != "Long" ||
			!slices.Equal(positions(read.Thread.Messages), test.want) || read.HasMore == nil || *read.HasMore != test.more || read.NextAfter == nil || *read.NextAfter != test.next {
			t.Fatalf("get_thread %s = %+v", test.arguments, called)
		}
	}

	// Without the new arguments, every way of reading a thread returns all of it.
	for _, path := range []string{thread, thread + "/view"} {
		var whole struct {
			Thread struct {
				Messages []message `json:"messages"`
			} `json:"thread"`
		}
		get(path, &whole)
		if !slices.Equal(positions(whole.Thread.Messages), upTo(1, 120)) {
			t.Fatalf("GET %s returned %v", path, positions(whole.Thread.Messages))
		}
	}
	whole := callTool(server, "get_thread", `{"thread_id":"`+created.Thread.ID+`"}`)
	var called struct {
		Result struct {
			StructuredContent struct {
				Thread struct {
					Messages []message `json:"messages"`
				} `json:"thread"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	decode(whole.Body.Bytes(), &called)
	if !slices.Equal(positions(called.Result.StructuredContent.Thread.Messages), upTo(1, 120)) || strings.Contains(whole.Body.String(), "next_after") {
		t.Fatalf("get_thread without arguments returned %v", positions(called.Result.StructuredContent.Thread.Messages))
	}
}
