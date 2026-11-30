package askai

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	openai "github.com/sashabaranov/go-openai"
)

func setSyntheticActiveChat(t *testing.T, id string, cancel context.CancelFunc) {
	t.Helper()
	chatStatusMu.Lock()
	ChatStatus[id] = true
	chatCancel[id] = cancel
	chatStatusMu.Unlock()
	t.Cleanup(func() { chatStatusMu.Lock(); delete(ChatStatus, id); delete(chatCancel, id); chatStatusMu.Unlock() })
}

func TestLocalAIStopCancelsActualSDKRequest(t *testing.T) {
	localAIFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	stubAIClient(t, func(request *http.Request) (*http.Response, error) {
		close(started)
		<-request.Context().Done()
		return nil, request.Context().Err()
	})
	client, err := configuredAIClient("openai", officialBase("openai"), "synthetic-key", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	id := "synthetic-cancel"
	setSyntheticActiveChat(t, id, cancel)
	o := &OpenAI{Ctx: ctx, Client: client, ChatId: id}
	done := make(chan error, 1)
	go func() {
		done <- o.CreateChatCompletionStream(nil, openai.ChatCompletionRequest{Model: "synthetic-model", Messages: []openai.ChatCompletionMessage{{Role: "user", Content: "synthetic"}}, Stream: true, MaxTokens: 256}, false)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("SDK request did not start")
	}
	if err := Stop(id); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled SDK stream reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("Stop did not cancel SDK request")
	}
}

func TestLocalAIStreamRejectsEmptyIncompleteAndToolResponses(t *testing.T) {
	localAIFixture(t)
	for _, payload := range []string{
		"data: {\"choices\":[]}\n\ndata: [DONE]\n\n",
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"tool\",\"type\":\"function\",\"function\":{\"name\":\"http_request\",\"arguments\":\"{}\"}}]}}]}\n\n",
	} {
		calls := 0
		stubAIClient(t, func(*http.Request) (*http.Response, error) {
			calls++
			response := aiResponse(200, payload)
			response.Header.Set("Content-Type", "text/event-stream")
			return response, nil
		})
		client, err := configuredAIClient("openai", officialBase("openai"), "synthetic-key", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		id := "synthetic-refuse"
		setSyntheticActiveChat(t, id, func() {})
		o := &OpenAI{Ctx: context.Background(), Client: client, ChatId: id}
		if err := o.CreateChatCompletionStream(nil, openai.ChatCompletionRequest{Model: "synthetic-model", Stream: true, MaxTokens: 256}, false); err == nil || calls != 1 {
			t.Fatal("invalid stream accepted or tool recursively invoked")
		}
	}
}

func TestLocalAIStreamingFlushesBeforeUpstreamCompletion(t *testing.T) {
	localAIFixture(t)
	allowFinal := make(chan struct{})
	stubAIClient(t, func(request *http.Request) (*http.Response, error) {
		reader, writer := io.Pipe()
		go func() {
			defer writer.Close()
			_, _ = io.WriteString(writer, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hello\"},\"finish_reason\":null}]}\n\n")
			select {
			case <-allowFinal:
			case <-request.Context().Done():
				return
			}
			_, _ = io.WriteString(writer, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":3,\"total_tokens\":7}}\n\ndata: [DONE]\n\n")
		}()
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader}, nil
	})
	id := "synthetic-success"
	if err := os.MkdirAll(filepath.Join(CHAT_CONFIG_PATH, id), 0700); err != nil {
		t.Fatal(err)
	}
	setSyntheticActiveChat(t, id, func() {})
	client, err := configuredAIClient("openai", officialBase("openai"), "synthetic-key", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	server := g.Server(fmt.Sprintf("ai-sse-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	finished := make(chan error, 1)
	server.BindHandler("/stream", func(r *ghttp.Request) {
		defer close(finished) // GoFrame WriteExit ends the request via its sentinel panic.
		r.Response.Header().Set("Content-Type", "text/event-stream")
		o := &OpenAI{Ctx: r.Context(), Client: client, ChatId: id, Usage: ChatUsage{Estimated: true}}
		finished <- o.CreateChatCompletionStream(r, openai.ChatCompletionRequest{Model: "synthetic-model", Stream: true, MaxTokens: 256}, false)
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	httpClient := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	response, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/stream", server.GetListenedPort()))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	seen := false
	for !seen {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		seen = strings.Contains(line, `"content":"hello"`)
	}
	// The final provider chunk has not been permitted yet, so observing hello
	// proves that the application did not buffer the whole provider response.
	close(allowFinal)
	if _, err = io.ReadAll(reader); err != nil {
		t.Fatal(err)
	}
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
	messages := GetMessages(id)
	if len(messages) != 2 || messages[1].Usage.Estimated || messages[1].Usage.TotalTokens != 7 {
		t.Fatal("provider-reported usage did not replace local estimate")
	}
}

func TestLocalAILocalTokenEstimateDoesNotFetchVocabulary(t *testing.T) {
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	o := &OpenAI{}
	value, err := o.CalculateTokens("合成 café", false)
	if err != nil || value != len([]rune("合成 café")) {
		t.Fatal("local token estimate failed")
	}
	o.CalculatePromptTokens("synthetic")
	if !o.Usage.Estimated {
		t.Fatal("local approximation must be marked estimated")
	}
	if !strings.Contains(o.HttpRequestTool("https://synthetic.example.invalid"), "不执行") {
		t.Fatal("local mode exposed unrestricted legacy webpage tool")
	}
}

func TestLocalAIHTTPDisconnectCancelsSDKContext(t *testing.T) {
	localAIFixture(t)
	started, cancelled := make(chan struct{}), make(chan struct{})
	stubAIClient(t, func(request *http.Request) (*http.Response, error) {
		close(started)
		<-request.Context().Done()
		close(cancelled)
		return nil, request.Context().Err()
	})
	client, err := configuredAIClient("openai", officialBase("openai"), "synthetic-key", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	server := g.Server(fmt.Sprintf("ai-disconnect-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.BindHandler("/stream", func(r *ghttp.Request) {
		o := &OpenAI{Ctx: r.Context(), Client: client}
		_ = o.CreateChatCompletionStream(r, openai.ChatCompletionRequest{Model: "synthetic-model", Stream: true, MaxTokens: 256}, false)
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/stream", server.GetListenedPort()), nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		response, _ := (&http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 3 * time.Second}).Do(request)
		if response != nil {
			response.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("provider request not reached")
	}
	cancel()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("HTTP disconnect did not propagate to SDK context")
	}
	<-done
}
