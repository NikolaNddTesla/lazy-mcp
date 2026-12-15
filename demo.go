package main

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoInput struct {
	Text string `json:"text"`
}
type addInput struct {
	A float64 `json:"a"`
	B float64 `json:"b"`
}
type sum struct {
	Sum float64 `json:"sum"`
}

func demoServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "lazy-mcp-demo", Version: version}, &mcp.ServerOptions{Logger: quiet})
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echo a text string / 回显文本"}, func(_ context.Context, _ *mcp.CallToolRequest, v echoInput) (*mcp.CallToolResult, echoInput, error) {
		return nil, v, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "add", Description: "Add two numbers / 两个数字相加"}, func(_ context.Context, _ *mcp.CallToolRequest, v addInput) (*mcp.CallToolResult, sum, error) {
		return nil, sum{v.A + v.B}, nil
	})
	return server
}
