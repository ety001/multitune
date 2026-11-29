package mcp

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// addTool 注册一个工具并复用全局 SchemaCache（摊薄每请求的 schema 重建）。
// 签名错误由 SDK 内部 panic，属编程错误直接暴露。
func addTool[In, Out any](s *mcpsdk.Server, name, description string, annotations *mcpsdk.ToolAnnotations, handler mcpsdk.ToolHandlerFor[In, Out]) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        name,
		Description: description,
		Annotations: annotations,
	}, handler)
}

// boolp 返回字面量地址，供 ToolAnnotations 的 *bool 字段使用
func boolp(b bool) *bool { return &b }

// deleteOutput 删除后的确认输出：声明删除了什么，避免返回空值
type deleteOutput struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}
