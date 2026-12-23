package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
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
	return callMCPToolOn(t, service, "conn-1", tool, args, lifecycle)
}

func callMCPToolOn(t *testing.T, service *Service, connectionID, tool string, args map[string]any, lifecycle json.RawMessage) (map[string]any, *Error) {
	t.Helper()
	params := map[string]any{"connectionId": connectionID, "tool": tool, "arguments": args}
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

// mcpToolAccess 是 manifest 与 mcp/tools 约定的工具访问等级镜像：
// read 免审批，write 需用户授权，full 是真正改库/高风险调用。
var mcpToolAccess = map[string]string{
	"archery_list_instances":           "read",
	"archery_list_databases":           "read",
	"archery_list_tables":              "read",
	"archery_table_schema":             "read",
	"archery_table_dictionary":         "read",
	"archery_run_query":                "read",
	"archery_query_history":            "read",
	"archery_list_workflows":           "read",
	"archery_workflow_detail":          "read",
	"archery_workflow_log":             "read",
	"archery_workflow_todos":           "read",
	"archery_workflow_query_options":   "read",
	"archery_workflow_group_options":   "read",
	"archery_sql_check":                "read",
	"archery_workflow_rollback_sql":    "read",
	"archery_workflow_submit":          "write",
	"archery_workflow_audit":           "write",
	"archery_workflow_execute":         "full",
	"archery_workflow_schedule":        "write",
	"archery_workflow_alter_run_date":  "write",
	"archery_workflow_rollback_submit": "write",
	"archery_list_privileges":          "read",
	"archery_privilege_detail":         "read",
	"archery_privilege_options":        "read",
	"archery_privilege_instances":      "read",
	"archery_privilege_auditors":       "read",
	"archery_privilege_apply":          "write",
	"archery_privilege_audit":          "write",
}

// mcpExpectedDBWriteTools 是会真正改数据库的工具白名单：只读连接必须在 sidecar 侧拦截。
// 权限工单只写 Archery 平台工单，沿用既有 RPC 语义，不受 read_only 拦截。
var mcpExpectedDBWriteTools = []string{
	"archery_workflow_submit",
	"archery_workflow_audit",
	"archery_workflow_execute",
	"archery_workflow_schedule",
	"archery_workflow_alter_run_date",
	"archery_workflow_rollback_submit",
}

// mcpDBWriteToolNames 从生产 catalog 读取 requiresDBWrite，避免测试维护第二份标记。
func mcpDBWriteToolNames() []string {
	names := []string{}
	for _, entry := range mcpCatalog() {
		if entry.requiresDBWrite {
			names = append(names, entry.tool.Name)
		}
	}
	sort.Strings(names)
	return names
}

// TestMCPManifestDeclaresEveryTool 锁死 manifest 与 mcp/tools 的一致性：
// 外部 dbx MCP server 只暴露 manifest 里显式声明过 access 的工具。
func TestMCPManifestDeclaresEveryTool(t *testing.T) {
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
	hasWorkbench := false
	for _, permission := range manifest.Permissions {
		switch permission {
		case "host.ai":
			hasAI = true
		case "host.workbench":
			hasWorkbench = true
		}
	}
	if !hasWorkbench {
		t.Fatalf("permissions = %v, want host.workbench", manifest.Permissions)
	}
	if hasAI {
		t.Fatalf("permissions = %v, host.ai is only for the workbench ai.* bridge, not MCP tools", manifest.Permissions)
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
		if _, ok := toolsets[spec.Toolset]; !ok {
			t.Fatalf("tool %q toolset = %q, want one of %v", name, spec.Toolset, declared.Toolsets)
		}
	}
	for name, want := range mcpToolAccess {
		spec, ok := declared.Tools[name]
		if !ok {
			t.Fatalf("manifest mcp.tools is missing %q", name)
		}
		if spec.Access != want {
			t.Fatalf("tool %q access = %q, want %q", name, spec.Access, want)
		}
	}
}

// TestMCPToolsAreSelfDescribing 校验工具清单本身：access 与注解一致、带 schema、参数名合规。
func TestMCPToolsAreSelfDescribing(t *testing.T) {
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
		access, ok := mcpToolAccess[tool.Name]
		if !ok {
			t.Fatalf("tool %q has no expected access declaration", tool.Name)
		}
		wantReadOnly := access == "read"
		if tool.Annotations["readOnlyHint"] != wantReadOnly {
			t.Fatalf("tool %q annotations = %v, want readOnlyHint=%v", tool.Name, tool.Annotations, wantReadOnly)
		}
		if access == "full" && tool.Annotations["destructiveHint"] != true {
			t.Fatalf("tool %q annotations = %v, want destructiveHint=true", tool.Name, tool.Annotations)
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
	if len(tools) != len(mcpToolAccess) {
		t.Fatalf("tool count = %d, want %d (got %s)", len(tools), len(mcpToolAccess), strings.Join(names, ","))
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
		"(UPDATE demo_schedule.t SET a = 1)",
		"select 1; drop table demo_schedule.t",
		"select 'a;'; drop table demo_schedule.t",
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

// TestMCPCallRejectsWriteSemanticsBehindReadKeyword 防止 WITH 前缀 DML、SELECT 落盘、加锁读
// 与可执行注释借只读关键字绕过硬闸门。
func TestMCPCallRejectsWriteSemanticsBehindReadKeyword(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"WITH c AS (SELECT 1) DELETE FROM demo_schedule.t WHERE id = 1",
		"WITH c AS (SELECT 1) UPDATE demo_schedule.t SET a = 1",
		"SELECT * FROM demo_schedule.t INTO OUTFILE '/tmp/leak.txt'",
		"SELECT * FROM demo_schedule.t INTO DUMPFILE '/tmp/leak.txt'",
		"SELECT * FROM demo_schedule.t FOR UPDATE",
		"SELECT * FROM demo_schedule.t LOCK IN SHARE MODE",
		"SELECT 1 /*! INTO OUTFILE '/tmp/leak.txt' */",
		"SELECT REPLACE(name,'a','b') INTO OUTFILE '/tmp/x' FROM demo_schedule.t",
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

// TestMCPCallRejectsDashCommentLexicalBypass 防止把 MySQL 不认的 "--1"/"--+1"
// 当成行注释删掉，从而掩盖 INTO OUTFILE 等写语义。
func TestMCPCallRejectsDashCommentLexicalBypass(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT 1--1 INTO OUTFILE '/tmp/x'",
		"SELECT 1--+1 INTO OUTFILE '/tmp/x'",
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

// TestMCPCallRejectsForShareLockingRead 防止 MySQL 8.0 FOR SHARE 系列加锁读被放行。
func TestMCPCallRejectsForShareLockingRead(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT * FROM demo_schedule.t FOR SHARE",
		"SELECT * FROM demo_schedule.t FOR SHARE NOWAIT",
		"SELECT * FROM demo_schedule.t FOR SHARE SKIP LOCKED",
		"SELECT * FROM demo_schedule.t FOR SHARE OF t",
		"WITH c AS (SELECT 1) SELECT * FROM c FOR SHARE",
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

// TestMCPCallRejectsMariaDBExecutableComment 防止 MariaDB 可执行注释 /*M! ... */
//（含版本号 /*M!50000 ... */）被当成普通注释放行，掩盖 INTO OUTFILE / FOR UPDATE 等写语义。
func TestMCPCallRejectsMariaDBExecutableComment(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT 1 /*M!50000 INTO OUTFILE '/tmp/x' */",
		"SELECT * FROM demo_schedule.t /*M! FOR UPDATE */",
		"SELECT * FROM demo_schedule.t /*M! INTO OUTFILE '/tmp/x' */",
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

// TestMCPCallRejectsForKeyShareLockingRead 防止 PostgreSQL 的 FOR KEY SHARE
// 加锁读绕过硬闸门（FOR NO KEY UPDATE 已被 update 词级黑名单覆盖）。
func TestMCPCallRejectsForKeyShareLockingRead(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT * FROM demo_schedule.t FOR KEY SHARE",
		"SELECT * FROM demo_schedule.t FOR KEY SHARE OF t",
		"SELECT * FROM demo_schedule.t FOR KEY SHARE NOWAIT",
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

// TestMCPCallRejectsExplainAnalyzeDDL 防止 PostgreSQL 的 EXPLAIN ANALYZE
// 真实执行 CREATE TABLE AS / CREATE MATERIALIZED VIEW AS 建表（不只出计划）。
func TestMCPCallRejectsExplainAnalyzeDDL(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"EXPLAIN ANALYZE CREATE TABLE demo_schedule.t2 AS SELECT 1",
		"EXPLAIN (ANALYZE) CREATE MATERIALIZED VIEW demo_schedule.mv AS SELECT 1",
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

// TestMCPCallRejectsSessionLockFunctions 防止会话级锁函数（不随语句结束释放）绕过闸门；
// 走短语判定，避免被「后跟 ( 跳过词级检查」的函数豁免放行。
func TestMCPCallRejectsSessionLockFunctions(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT GET_LOCK('mcp-gate', 10)",
		"SELECT pg_advisory_lock(123)",
		"SELECT pg_try_advisory_lock(123)",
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

// TestMCPCallAllowsParenthesizedSelect 括号前缀的合法只读语句不应被误伤。
func TestMCPCallAllowsParenthesizedSelect(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"(SELECT 1)",
		"((SELECT 1))",
		"(WITH c AS (SELECT 1) SELECT n FROM c)",
		"(WITH RECURSIVE c AS (SELECT 1) SELECT n FROM c)",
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

// TestMCPCallAllowsCommentedSelect 确认白名单不会被前置注释误伤。
func TestMCPCallAllowsCommentedSelect(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"-- 只看一行\nselect 1 as n",
		"/* bulk */ show tables",
		"explain select 1",
		"with t as (select 1 as n) select n from t",
		"EXPLAIN ANALYZE SELECT 1",
		"EXPLAIN CREATE TABLE demo_schedule.x AS SELECT 1",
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

// TestMCPCallAllowsReadOnlyStringFunctions 词级黑名单对后面紧跟 ( 的函数调用不生效，
// REPLACE()/INSERT() 这类只读字符串函数不应被误伤。
func TestMCPCallAllowsReadOnlyStringFunctions(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT REPLACE(name,'a','b') FROM demo_schedule.t",
		"SELECT INSERT('hello',2,3,'XX') AS s",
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

// TestMCPCallAllowsSemicolonInsideStringLiteral 字符串/标识符字面量里的分号
// 不构成多语句，单语句检查应先掩码再找 ;。
func TestMCPCallAllowsSemicolonInsideStringLiteral(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		"SELECT 'a;b'",
		"SELECT \"a;b\" AS s",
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

// TestMCPCallRejectsPGStringLexicalBypass 防止普通字符串里的反斜杠被误当转义，
// 掩盖 COMMIT + 写语句的多语句 payload（PG standard_conforming_strings=on）。
func TestMCPCallRejectsPGStringLexicalBypass(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT 'a\'; COMMIT; DELETE FROM t RETURNING 1; -- '`,
		`SELECT 'a\'; COMMIT; SET TRANSACTION READ WRITE; DELETE FROM t RETURNING 1; -- '`,
		`SELECT 'a\'; COMMIT; CREATE TABLE x AS SELECT 1; -- '`,
		`SELECT 'a\'; COMMIT; pg_advisory_lock(1); -- '`,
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

// TestMCPCallRejectsPGDollarQuoteBypass 防止 dollar-quote 里的单引号吞掉掩码，
// 让 FOR UPDATE / 多语句逃过闸门。
func TestMCPCallRejectsPGDollarQuoteBypass(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT * FROM t WHERE x = $$'$$ FOR UPDATE`,
		`SELECT * FROM t WHERE x = $tag$'$tag$ FOR KEY SHARE`,
		`SELECT $$a;b$$; DELETE FROM t RETURNING 1`,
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

// TestMCPCallRejectsQuotedIdentifierLockBypass 防止引号标识符与 shared 变体
// 绕过会话级锁函数拦截（掩码前原始文本匹配）。
func TestMCPCallRejectsQuotedIdentifierLockBypass(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT "pg_advisory_lock"(123)`,
		"SELECT `get_lock`('a',1)",
		`SELECT pg_advisory_lock_shared(123)`,
		`SELECT pg_try_advisory_lock_shared(123)`,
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

// TestMCPCallAllowsPGLexicalForms 按 PG 词法合法的只读形态不应被误伤：
// 仅 E'...' 认反斜杠、普通字符串只认 '' 双写、dollar-quote 内分号合法。
func TestMCPCallAllowsPGLexicalForms(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT 'a'';b'`,       // '' 双写，分号在字面量内
		`SELECT 'a\' AS c`,     // 普通字符串不认反斜杠转义：'a\' 结束于第二个引号
		`SELECT E'a\'b'`,       // E'' 认反斜杠转义，是单条只读语句
		`SELECT $$a;b$$`,       // dollar-quote 内分号合法
		`SELECT $tag$a;b$tag$`, // 带 tag 的 dollar-quote
		`SELECT 'text /*! x'`,  // 字符串内的可执行注释标记不触发闸门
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

// TestMCPCallRejectsNestedBlockComment 防止 PG 嵌套块注释 /* /* */ */ 的方言歧义
// 把后续字符串/写语义掩盖掉（MySQL 不嵌套，无法区分时从严拒绝）。
func TestMCPCallRejectsNestedBlockComment(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT 1 /* /* */ ' */ ; COMMIT; DELETE FROM t RETURNING 1; -- '`,
		`SELECT 1 /* /* */ */ ; DELETE FROM t RETURNING 1`,
		`SELECT 1 /* /* */ */`,
		`SELECT 1 /* unclosed`,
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

// TestMCPCallRejectsDollarQuoteWithoutSeparator 防止紧跟标识符的 $$ 被误当
// dollar-quote 起点（PG 要求 dollar-quote 与标识符用空白分隔）。
func TestMCPCallRejectsDollarQuoteWithoutSeparator(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT 1 AS a$$; COMMIT; DELETE FROM t RETURNING 1; SELECT $$x$$`,
		`SELECT 1 AS tag$dq$; COMMIT; DELETE FROM t RETURNING 1; SELECT $dq$x$dq$`,
		`SELECT $$unclosed; DELETE FROM t`,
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

// TestMCPCallRejectsSessionLockWithCommentsAndSchema 在掩码后的 token 序列上识别
// 会话级锁函数调用（允许名字与 ( 之间有空白/注释，覆盖引号标识符与 schema 限定）。
func TestMCPCallRejectsSessionLockWithCommentsAndSchema(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT "pg_advisory_lock" /*x*/ (123456)`,
		`SELECT pg_advisory_lock_shared /*x*/ (123456)`,
		`SELECT pg_catalog.pg_advisory_lock /*x*/ (123456)`,
		`SELECT "pg_catalog"."pg_advisory_lock" /*x*/ (123456)`,
		"SELECT pg_try_advisory_lock_shared -- c\n (123456)",
		`SELECT GET_LOCK /*x*/ ('a',1)`,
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

// TestMCPCallAllowsLexicalGuards 合法只读形态守卫：普通注释、引号标识符、
// U&'' 字符串、dollar-quote 与标识符相邻的 $$ 均不应误伤。
func TestMCPCallAllowsLexicalGuards(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT 1 /* plain comment */`,
		`SELECT "UPDATE" AS col FROM demo_schedule.t`,
		`SELECT 1 AS a$$x$$`,
		`SELECT U&'d\0061t\+000061'`,
		`SELECT $$a;b$$`,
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

// TestMCPCallRejectsUnicodeEscapeStringBypass U&'' 中反斜杠只用于 Unicode 转义，
// 单引号仍只能 '' 双写；不能把它当反斜杠转义字符串吞掉后续多语句。
func TestMCPCallRejectsUnicodeEscapeStringBypass(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)

	for _, sql := range []string{
		`SELECT U&'a\'; COMMIT; DELETE FROM t RETURNING 1; -- '`,
		`SELECT U&'a' UESCAPE '!'; COMMIT; DELETE FROM t RETURNING 1`,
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

// TestMCPArgsToWorkflowRequest 覆盖工单参数从 MCP 工具入参到 RPC Request 的翻译。
func TestMCPArgsToWorkflowRequest(t *testing.T) {
	got := mcpArgsToRequest(map[string]any{
		"instanceId":   3,
		"groupId":      5,
		"workflowId":   42,
		"workflowType": 2,
		"applyId":      7,
		"auditId":      9,
		"privType":     2,
		"auditStatus":  1,
		"backup":       true,
		"audit":        true,
		"title":        "MCP 工单",
		"groupName":    "DBA",
		"instanceName": "demo-mysql",
		"dbName":       "demo_schedule",
		"sql":          "update t set a = 1",
		"demandUrl":    "https://example.com",
		"remark":       "变更原因",
		"validDate":    "2026-12-31",
		"status":       "workflow_manreviewing",
		"action":       "pass",
		"mode":         "auto",
		"runDate":      "2026-12-12 10:00",
		"runDateStart": "2026-12-12 10:00",
		"runDateEnd":   "2026-12-12 11:00",
		"dbList":       []any{"db1", "db2"},
		"tableList":    "t1,t2",
	})
	cases := []struct {
		name string
		got  any
		want any
	}{
		{"instanceId", got.InstanceID, 3},
		{"groupId", got.GroupID, 5},
		{"workflowId", got.WorkflowID, 42},
		{"workflowType", got.WorkflowType, 2},
		{"applyId", got.ApplyID, 7},
		{"auditId", got.AuditID, 9},
		{"privType", got.PrivType, 2},
		{"auditStatus", got.AuditStatus, 1},
		{"backup", got.Backup, true},
		{"audit", got.Audit, true},
		{"title", got.Title, "MCP 工单"},
		{"groupName", got.GroupName, "DBA"},
		{"instanceName", got.InstanceName, "demo-mysql"},
		{"dbName", got.DBName, "demo_schedule"},
		{"sql", got.SQLText, "update t set a = 1"},
		{"demandUrl", got.DemandURL, "https://example.com"},
		{"remark", got.Remark, "变更原因"},
		{"validDate", got.ValidDate, "2026-12-31"},
		{"status", got.Status, "workflow_manreviewing"},
		{"action", got.Action, "pass"},
		{"mode", got.Mode, "auto"},
		{"runDate", got.RunDate, "2026-12-12 10:00"},
		{"runDateStart", got.RunDateStart, "2026-12-12 10:00"},
		{"runDateEnd", got.RunDateEnd, "2026-12-12 11:00"},
		{"dbList", got.DBList, []string{"db1", "db2"}},
		{"tableList", got.TableList, []string{"t1", "t2"}},
	}
	for _, tc := range cases {
		if fmt.Sprint(tc.got) != fmt.Sprint(tc.want) {
			t.Fatalf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

// TestMCPDBWriteToolFlagsMatchCatalog 把生产 requiresDBWrite 标记与显式白名单绑定，
// 防止新增改库工具漏标后所有只读连接测试仍然通过。
func TestMCPDBWriteToolFlagsMatchCatalog(t *testing.T) {
	got := mcpDBWriteToolNames()
	want := append([]string(nil), mcpExpectedDBWriteTools...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("requiresDBWrite tools = %v, want %v", got, want)
	}
	platformWrite := map[string]struct{}{
		"archery_privilege_apply": {},
		"archery_privilege_audit": {},
	}
	for name, access := range mcpToolAccess {
		if access != "write" && access != "full" {
			continue
		}
		if _, ok := platformWrite[name]; ok {
			continue
		}
		found := false
		for _, flagged := range got {
			if flagged == name {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("write/full tool %q is missing requiresDBWrite", name)
		}
	}
}

// TestMCPDBWriteToolsRejectReadOnlyConnection 是 mcp/call 绕过 Handle 写守卫后的补偿闸门。
func TestMCPDBWriteToolsRejectReadOnlyConnection(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := NewService()
	lifecycle := connectParams(t, fake, func(payload map[string]any) {
		connection := payload["connection"].(map[string]any)
		connection["external_config"].(map[string]any)["read_only"] = true
	})
	for _, tool := range mcpDBWriteToolNames() {
		_, rpcErr := callMCPTool(t, service, tool, map[string]any{}, lifecycle)
		if rpcErr == nil || rpcErr.Kind != "read_only" {
			t.Fatalf("%s on read-only connection: error = %+v, want read_only", tool, rpcErr)
		}
	}
	// 只读工具不受影响。
	payload, rpcErr := callMCPTool(t, service, "archery_list_instances", map[string]any{}, lifecycle)
	if rpcErr != nil {
		t.Fatalf("read tool on read-only connection: %+v", rpcErr)
	}
	if !strings.Contains(mcpText(t, payload), "demo-mysql") {
		t.Fatalf("read tool returned no instances: %v", payload)
	}
}

// TestMCPWorkflowToolsValidateRequiredArguments 确保写工具在打到 Archery 前做参数校验。
func TestMCPWorkflowToolsValidateRequiredArguments(t *testing.T) {
	fake := newRPCFake(t, rpcFakeOptions{instances: []any{map[string]any{"id": 1, "instance_name": "demo-mysql"}}})
	service := connectedMCP(t, fake)
	cases := []struct {
		tool string
		args map[string]any
	}{
		{"archery_workflow_detail", map[string]any{}},
		{"archery_workflow_log", map[string]any{}},
		{"archery_workflow_submit", map[string]any{"title": "MCP 工单"}},
		{"archery_workflow_audit", map[string]any{"workflowId": 1}},
		{"archery_workflow_schedule", map[string]any{"workflowId": 1}},
		{"archery_workflow_alter_run_date", map[string]any{"workflowId": 1, "runDateStart": "2026-12-12 10:00"}},
		{"archery_workflow_rollback_submit", map[string]any{"workflowId": 1}},
		{"archery_privilege_detail", map[string]any{}},
		{"archery_privilege_apply", map[string]any{"title": "申请"}},
		{"archery_privilege_audit", map[string]any{"applyId": 1}},
	}
	for _, tc := range cases {
		_, rpcErr := callMCPTool(t, service, tc.tool, tc.args, nil)
		if rpcErr == nil || rpcErr.Kind != "invalid_params" {
			t.Fatalf("%s args %v: error = %+v, want invalid_params", tc.tool, tc.args, rpcErr)
		}
	}
}

// TestMCPCallWorkflowSubmitMapsArguments 端到端确认 MCP 提交工具把参数写进 Archery 请求体。
func TestMCPCallWorkflowSubmitMapsArguments(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	payload, rpcErr := callMCPToolOn(t, service, "conn-wf", "archery_workflow_submit", map[string]any{
		"title":        "MCP 提交",
		"groupId":      2,
		"instanceId":   3,
		"dbName":       "demo_schedule",
		"sql":          "update t set a = 1",
		"demandUrl":    "https://example.com",
		"backup":       true,
		"runDateStart": "2026-12-12 10:00",
		"runDateEnd":   "2026-12-12 11:00",
	}, nil)
	if rpcErr != nil {
		t.Fatalf("mcp/call submit: %+v", rpcErr)
	}
	if text := mcpText(t, payload); !strings.Contains(text, "77") {
		t.Fatalf("submit result missing workflow id: %s", text)
	}
	body := fake.Body("/api/v1/workflow/")
	workflow, ok := body["workflow"].(map[string]any)
	if !ok {
		t.Fatalf("submit body = %v, want workflow object", body)
	}
	if workflow["workflow_name"] != "MCP 提交" || fmt.Sprint(workflow["group_id"]) != "2" {
		t.Fatalf("submit workflow = %v, want workflow_name/group_id mapped", workflow)
	}
	if fmt.Sprint(workflow["is_backup"]) != "true" {
		t.Fatalf("submit workflow = %v, want backup mapped", workflow)
	}
	if !strings.Contains(fmt.Sprint(body["sql_content"]), "update t set a = 1") {
		t.Fatalf("submit body sql = %v, want SQL text mapped", body["sql_content"])
	}
}

// TestMCPCallRollbackSubmitRejectsMismatchedTarget 防止回滚语句被提交到与原工单不同的目标。
func TestMCPCallRollbackSubmitRejectsMismatchedTarget(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	_, rpcErr := callMCPToolOn(t, service, "conn-wf", "archery_workflow_rollback_submit", map[string]any{
		"workflowId": 9,
		"title":      "MCP 回滚",
		"groupId":    3,
		"instanceId": 13,
		"dbName":     "other_db",
	}, nil)
	if rpcErr == nil || rpcErr.Kind != "invalid_params" {
		t.Fatalf("mismatched rollback target: error = %+v, want invalid_params", rpcErr)
	}
	if fake.Body("/api/v1/workflow/") != nil {
		t.Fatal("mismatched rollback target must not reach Archery")
	}
}

// TestMCPCallRollbackSubmitLocksTargetFromOriginalWorkflow 目标参数省略时由服务端从原工单推导。
func TestMCPCallRollbackSubmitLocksTargetFromOriginalWorkflow(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	payload, rpcErr := callMCPToolOn(t, service, "conn-wf", "archery_workflow_rollback_submit", map[string]any{
		"workflowId": 9,
		"title":      "MCP 回滚",
	}, nil)
	if rpcErr != nil {
		t.Fatalf("mcp/call rollback submit: %+v", rpcErr)
	}
	if text := mcpText(t, payload); !strings.Contains(text, "77") {
		t.Fatalf("rollback result missing workflow id: %s", text)
	}
	body := fake.Body("/api/v1/workflow/")
	workflow, ok := body["workflow"].(map[string]any)
	if !ok {
		t.Fatalf("rollback submit body = %v, want workflow object", body)
	}
	if fmt.Sprint(workflow["group_id"]) != "3" || fmt.Sprint(workflow["instance"]) != "12" || workflow["db_name"] != "materials_test" {
		t.Fatalf("rollback target = %v, want original workflow 3/12/materials_test", workflow)
	}
}

func TestMCPWorkflowTodoFilterArgsAndSchema(t *testing.T) {
	got := mcpArgsToRequest(map[string]any{
		"applicant":   "廖思源",
		"createdFrom": "2026-11-01",
		"createdTo":   "2026-11-05",
	})
	value := reflect.ValueOf(got)
	cases := map[string]string{
		"Applicant":   "廖思源",
		"CreatedFrom": "2026-11-01",
		"CreatedTo":   "2026-11-05",
	}
	for name, want := range cases {
		field := value.FieldByName(name)
		if !field.IsValid() {
			t.Fatalf("Request.%s is missing", name)
		}
		if field.Kind() != reflect.String || field.String() != want {
			t.Fatalf("Request.%s = %v, want %q", name, field.Interface(), want)
		}
	}

	for _, entry := range mcpCatalog() {
		if entry.tool.Name != "archery_workflow_todos" {
			continue
		}
		properties, ok := entry.tool.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Fatal("archery_workflow_todos has no properties")
		}
		for _, name := range []string{"applicant", "createdFrom", "createdTo"} {
			if _, ok := properties[name]; !ok {
				t.Fatalf("archery_workflow_todos schema missing %q", name)
			}
		}
		return
	}
	t.Fatal("archery_workflow_todos missing from MCP catalog")
}
