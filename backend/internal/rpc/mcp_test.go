package rpc

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
)

// mcpToolSpec 是 mcp/tools 返回的单个工具声明。
type mcpToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
}

// manifestMcp 是 manifest.json 里 mcp contribution 的测试镜像。
type manifestMcp struct {
	Type          string `json:"type"`
	ID            string `json:"id"`
	ExternalTools bool   `json:"external_tools"`
	AITools       *bool  `json:"ai_tools"`
	Toolsets      []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"toolsets"`
	Tools map[string]struct {
		Toolset string `json:"toolset"`
		Access  string `json:"access"`
	} `json:"tools"`
}

func (f *rpcFake) QueryForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queryForm
}

func decodeHandle(t *testing.T, value any) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	return decoded
}

func mcpToolList(t *testing.T, service *Service, params string) []mcpToolSpec {
	t.Helper()
	result, rpcErr := service.Handle(context.Background(), "mcp/tools", json.RawMessage(params))
	if rpcErr != nil {
		t.Fatalf("mcp/tools: %+v", rpcErr)
	}
	payload := decodeHandle(t, result)
	rawTools, ok := payload["tools"].([]any)
	if !ok || len(rawTools) == 0 {
		t.Fatalf("mcp/tools returned no tools: %v", payload)
	}
	tools := make([]mcpToolSpec, 0, len(rawTools))
	for _, raw := range rawTools {
		encoded, err := json.Marshal(raw)
		if err != nil {
			t.Fatalf("marshal tool: %v", err)
		}
		var spec mcpToolSpec
		if err := json.Unmarshal(encoded, &spec); err != nil {
			t.Fatalf("decode tool: %v", err)
		}
		tools = append(tools, spec)
	}
	return tools
}

// callMCPTool 调用 mcp/call；lifecycle 非空时原样作为该连接的 connect payload 下发。
func callMCPTool(t *testing.T, service *Service, tool string, args map[string]any, lifecycle json.RawMessage) (map[string]any, *Error) {
	t.Helper()
	params := map[string]any{"connectionId": "conn-1", "tool": tool, "arguments": args}
	if len(lifecycle) > 0 {
		var payload map[string]any
		if err := json.Unmarshal(lifecycle, &payload); err != nil {
			t.Fatalf("decode lifecycle: %v", err)
		}
		delete(payload, "connectionId")
		params["lifecycle"] = payload
	}
	encoded, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal mcp/call params: %v", err)
	}
	result, rpcErr := service.Handle(context.Background(), "mcp/call", encoded)
	if rpcErr != nil {
		return nil, rpcErr
	}
	return decodeHandle(t, result), nil
}

// mcpText 取 CallToolResult 里所有 text 内容拼成的正文，同时确认 isError 为假。
func mcpText(t *testing.T, payload map[string]any) string {
	t.Helper()
	if payload["isError"] == true {
		t.Fatalf("unexpected isError result: %v", payload)
	}
	rawContent, ok := payload["content"].([]any)
	if !ok || len(rawContent) == 0 {
		t.Fatalf("result has no content: %v", payload)
	}
	var builder strings.Builder
	for _, item := range rawContent {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("content entry is not an object: %v", item)
		}
		if entry["type"] != "text" {
			t.Fatalf("content type = %v, want text", entry["type"])
		}
		text, ok := entry["text"].(string)
		if !ok || strings.TrimSpace(text) == "" {
			t.Fatalf("content text is empty: %v", entry)
		}
		builder.WriteString(text)
	}
	return builder.String()
}

func connectedMCP(t *testing.T, fake *rpcFake) *Service {
	t.Helper()
	service := NewService()
	if _, rpcErr := service.Handle(context.Background(), "connection/connect", connectParams(t, fake, nil)); rpcErr != nil {
		t.Fatalf("connect: %+v", rpcErr)
	}
	return service
}

// TestMCPManifestDeclaresEveryToolReadOnly 锁死 manifest 与 mcp/tools 的一致性：
// 外部 dbx MCP server 只暴露 manifest 里显式声明过 access 的工具。
func TestMCPManifestDeclaresEveryToolReadOnly(t *testing.T) {
	raw, err := os.ReadFile("../../../manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest struct {
		Permissions   []string `json:"permissions"`
		Contributions []struct {
			Type string `json:"type"`
			manifestMcp
		} `json:"contributions"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}

	var declarations []manifestMcp
	for _, contribution := range manifest.Contributions {
		if contribution.Type == "mcp" {
			declarations = append(declarations, contribution.manifestMcp)
		}
	}
	if len(declarations) != 1 {
		t.Fatalf("mcp contributions = %d, want exactly 1", len(declarations))
	}
	declared := declarations[0]
	if !declared.ExternalTools {
		t.Fatalf("external_tools = false, want true")
	}
	if declared.AITools != nil && !*declared.AITools {
		t.Fatalf("ai_tools = false, want true (内置 AI 也应可用)")
	}
	if len(declared.Tools) == 0 {
		t.Fatalf("manifest mcp.tools is empty")
	}

	toolsets := map[string]struct{}{}
	for _, toolset := range declared.Toolsets {
		toolsets[toolset.ID] = struct{}{}
		if strings.TrimSpace(toolset.Title) == "" {
			t.Fatalf("toolset %q has no title", toolset.ID)
		}
	}

	hasAI := false
	for _, permission := range manifest.Permissions {
		if permission == "host.ai" {
			hasAI = true
		}
	}
	if !hasAI {
		t.Fatalf("permissions = %v, want host.ai", manifest.Permissions)
	}

	tools := mcpToolList(t, NewService(), `{"connectionId":"conn-1"}`)
	runtimeNames := make([]string, 0, len(tools))
	for _, tool := range tools {
		runtimeNames = append(runtimeNames, tool.Name)
		if _, ok := declared.Tools[tool.Name]; !ok {
			t.Fatalf("tool %q is exposed by mcp/tools but missing from manifest", tool.Name)
		}
	}
	manifestNames := make([]string, 0, len(declared.Tools))
	for name := range declared.Tools {
		manifestNames = append(manifestNames, name)
	}
	sort.Strings(runtimeNames)
	sort.Strings(manifestNames)
	if strings.Join(runtimeNames, ",") != strings.Join(manifestNames, ",") {
		t.Fatalf("mcp/tools = %v, manifest = %v", runtimeNames, manifestNames)
	}

	for name, spec := range declared.Tools {
		if spec.Access != "read" {
			t.Fatalf("tool %q access = %q, want read", name, spec.Access)
		}
		if _, ok := toolsets[spec.Toolset]; !ok {
			t.Fatalf("tool %q toolset = %q, want one of %v", name, spec.Toolset, declared.Toolsets)
		}
	}
}

// TestMCPToolsAreReadOnlyAndSelfDescribing 校验工具清单本身：全部只读、带 schema、参数名合规。
func TestMCPToolsAreReadOnlyAndSelfDescribing(t *testing.T) {
	tools := mcpToolList(t, NewService(), `{}`)
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
		if !strings.HasPrefix(tool.Name, "archery_") {
			t.Fatalf("tool %q is not namespaced", tool.Name)
		}
		if strings.TrimSpace(tool.Description) == "" {
			t.Fatalf("tool %q has no description", tool.Name)
		}
		if tool.Annotations["readOnlyHint"] != true {
			t.Fatalf("tool %q annotations = %v, want readOnlyHint=true", tool.Name, tool.Annotations)
		}
		if tool.InputSchema["type"] != "object" {
			t.Fatalf("tool %q inputSchema type = %v", tool.Name, tool.InputSchema["type"])
		}
		properties, ok := tool.InputSchema["properties"].(map[string]any)
		if !ok || len(properties) == 0 {
			t.Fatalf("tool %q has no properties", tool.Name)
		}
		if _, ok := properties["connectionId"]; !ok {
			t.Fatalf("tool %q schema must declare connectionId so the host can inject it", tool.Name)
		}
		for key := range properties {
			if len(key) > 64 || strings.ContainsAny(key, "-. ") {
				t.Fatalf("tool %q parameter %q violates the host parameter naming rule", tool.Name, key)
			}
		}
	}

	found := strings.Join(names, ",")
	for _, want := range []string{
		"archery_list_instances",
		"archery_list_databases",
		"archery_list_tables",
		"archery_table_schema",
		"archery_table_dictionary",
		"archery_run_query",
		"archery_query_history",
	} {
		if !strings.Contains(found, want) {
			t.Fatalf("mcp/tools is missing %q (got %s)", want, found)
		}
	}
	if len(tools) != 7 {
		t.Fatalf("tool count = %d, want 7", len(tools))
	}
}

// TestMCPCallQueryReturnsMarkdownTable 校验查询结果的文本形态（模型可读）。
func TestMCPCallQueryReturnsMarkdownTable(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	payload, rpcErr := callMCPTool(t, service, "archery_run_query", map[string]any{
		"instanceName": "demo-mysql",
		"dbName":       "demo_schedule",
		"sql":          "select 1 as n",
	}, nil)
	if rpcErr != nil {
		t.Fatalf("mcp/call: %+v", rpcErr)
	}
	text := mcpText(t, payload)
	for _, want := range []string{"| n |", "| --- |", "| 1 |", "Rows: 1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("query text missing %q:\n%s", want, text)
		}
	}
	if got := fake.QueryForm().Get("limit_num"); got != "100" {
		t.Fatalf("limit_num = %q, want default 100", got)
	}
}

// TestMCPCallClampsRowLimit 防止模型传入过大行数把结果撑爆。
func TestMCPCallClampsRowLimit(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	if _, rpcErr := callMCPTool(t, service, "archery_run_query", map[string]any{
		"instanceName": "demo-mysql",
		"dbName":       "demo_schedule",
		"sql":          "select 1 as n",
		"limitNum":     5000,
	}, nil); rpcErr != nil {
		t.Fatalf("mcp/call: %+v", rpcErr)
	}
	if got := fake.QueryForm().Get("limit_num"); got != "1000" {
		t.Fatalf("limit_num = %q, want clamped 1000", got)
	}
}

// TestMCPCallRejectsNonReadSQL 是外部暴露的硬闸门：只放行单条只读语句。
func TestMCPCallRejectsNonReadSQL(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"delete from demo_schedule.t where id = 1",
		"update demo_schedule.t set a = 1",
		"insert into demo_schedule.t (a) values (1)",
		"create table demo_schedule.t (id int)",
		"drop table demo_schedule.t",
		"truncate table demo_schedule.t",
		"alter table demo_schedule.t add column b int",
		"select 1; drop table demo_schedule.t",
		"/* hi */ grant all on *.* to someone",
	} {
		payload, rpcErr := callMCPTool(t, service, "archery_run_query", map[string]any{
			"instanceName": "demo-mysql",
			"dbName":       "demo_schedule",
			"sql":          sql,
		}, nil)
		if rpcErr == nil {
			t.Fatalf("%q must be rejected, got %v", sql, payload)
		}
		if rpcErr.Kind != "read_only_sql" {
			t.Fatalf("%q error kind = %q, want read_only_sql", sql, rpcErr.Kind)
		}
	}
	if got := fake.QueryForm().Get("sql_content"); got != "" {
		t.Fatalf("no SQL should reach Archery, got %q", got)
	}
}

// TestMCPCallAllowsCommentedSelect 确认白名单不会被前置注释误伤。
func TestMCPCallAllowsCommentedSelect(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"-- 只看一行\nselect 1 as n",
		"/* bulk */ show tables",
		"explain select 1",
		"with t as (select 1 as n) select n from t",
	} {
		if _, rpcErr := callMCPTool(t, service, "archery_run_query", map[string]any{
			"instanceName": "demo-mysql",
			"dbName":       "demo_schedule",
			"sql":          sql,
		}, nil); rpcErr != nil {
			t.Fatalf("%q should be allowed: %+v", sql, rpcErr)
		}
	}
}

// TestMCPCallUnknownTool 未知工具名不能被静默放过。
func TestMCPCallUnknownTool(t *testing.T) {
	service := NewService()
	_, rpcErr := callMCPTool(t, service, "archery_drop_everything", map[string]any{}, nil)
	if rpcErr == nil || rpcErr.Kind != "invalid_tool" {
		t.Fatalf("error = %+v, want invalid_tool", rpcErr)
	}
}

// TestMCPCallRequiresTarget 缺必填参数时报 invalid_params，而不是打到 Archery。
func TestMCPCallRequiresTarget(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	cases := []map[string]any{
		{"dbName": "demo_schedule", "sql": "select 1"},
		{"instanceName": "demo-mysql", "sql": "select 1"},
		{"instanceName": "demo-mysql", "dbName": "demo_schedule"},
	}
	for _, args := range cases {
		_, rpcErr := callMCPTool(t, service, "archery_run_query", args, nil)
		if rpcErr == nil || rpcErr.Kind != "invalid_params" {
			t.Fatalf("args %v error = %+v, want invalid_params", args, rpcErr)
		}
	}
}

// TestMCPCallListInstances 元数据类工具返回可解析的 JSON 文本。
func TestMCPCallListInstances(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql", "db_type": "mysql"}}})
	service := NewService()

	// 外部调用不一定先打开过工作台：lifecycle 里带着 connect payload，应能自建会话。
	payload, rpcErr := callMCPTool(t, service, "archery_list_instances", map[string]any{}, connectParams(t, fake, nil))
	if rpcErr != nil {
		t.Fatalf("mcp/call with lifecycle: %+v", rpcErr)
	}
	text := mcpText(t, payload)
	if !strings.Contains(text, "demo-mysql") {
		t.Fatalf("instances text missing demo-mysql:\n%s", text)
	}
	if fake.LoginCount() == 0 {
		t.Fatalf("lifecycle should bootstrap a session, logins = 0")
	}
}

// TestMCPCallMetadataNeedsArguments 库/表类工具的必填参数。
func TestMCPCallMetadataNeedsArguments(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	_, rpcErr := callMCPTool(t, service, "archery_list_tables", map[string]any{"instanceName": "demo-mysql"}, nil)
	if rpcErr == nil || rpcErr.Kind != "invalid_params" {
		t.Fatalf("list_tables error = %+v, want invalid_params", rpcErr)
	}
	_, rpcErr = callMCPTool(t, service, "archery_table_schema", map[string]any{"instanceName": "demo-mysql", "dbName": "demo_schedule"}, nil)
	if rpcErr == nil || rpcErr.Kind != "invalid_params" {
		t.Fatalf("table_schema error = %+v, want invalid_params", rpcErr)
	}
}
