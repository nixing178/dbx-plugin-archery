package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/nixing178/dbx-plugin-archery/internal/archery"
)

// 外部 MCP（dbx-mcp）通过 mcp/tools + mcp/call 两个方法读取本插件的工具。
// 这里只开放只读能力：SQL 上线工单的提交/审核/执行会真正改库，一律不出现在工具清单里。
// manifest.json 的 mcp.tools 必须与本文件的工具名逐一对应，否则宿主不会暴露给外部客户端。
const (
	mcpLimitDefault = 100
	mcpLimitMax     = 1000
)

type mcpToolDescriptor struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations"`
}

type mcpToolsResult struct {
	Tools []mcpToolDescriptor `json:"tools"`
}

type mcpTextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// mcpCallResult 是 MCP 的 CallToolResult，宿主原样转给模型/外部客户端。
type mcpCallResult struct {
	Content []mcpTextContent `json:"content"`
	IsError bool             `json:"isError"`
}

// mcpToolRunner 执行单个工具，返回给模型读的纯文本。
type mcpToolRunner func(ctx context.Context, service *Service, request Request) (string, *Error)

type mcpToolEntry struct {
	tool mcpToolDescriptor
	run  mcpToolRunner
}

func mcpStringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func mcpIntegerProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

// mcpAnnotations 全部工具都是只读：宿主对 readOnlyHint=true 的调用不弹审批，
// 非只读工具一律不开放，避免外部客户端静默改库。
func mcpAnnotations() map[string]any {
	return map[string]any{"readOnlyHint": true, "idempotentHint": true, "openWorldHint": false}
}

// mcpToolSchema 生成 inputSchema。connectionId 由宿主绑定并回填，
// 显式声明是为了让 host 把连接的 connectionId 注入到 arguments 里。
func mcpToolSchema(properties map[string]any, required []string) map[string]any {
	props := map[string]any{
		"connectionId": mcpStringProperty("DBX 连接 ID，由宿主自动绑定，模型无需填写"),
	}
	for name, property := range properties {
		props[name] = property
	}
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func mcpCatalog() []mcpToolEntry {
	return []mcpToolEntry{
		{
			tool: mcpToolDescriptor{
				Name:        "archery_list_instances",
				Description: "列出当前 Archery 账号可见的实例（实例名与数据库类型），用于确定后续工具的 instanceName。",
				InputSchema: mcpToolSchema(nil, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPListInstances,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_list_databases",
				Description: "列出指定实例下当前账号有权限访问的数据库。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("Archery 实例名，可先用 archery_list_instances 查询"),
				}, []string{"instanceName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPListDatabases,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_list_tables",
				Description: "列出指定实例与数据库下的表名。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("Archery 实例名"),
					"dbName":       mcpStringProperty("数据库名"),
				}, []string{"instanceName", "dbName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPListTables,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_table_schema",
				Description: "返回单表的表信息、列信息、索引信息与建表语句（Archery 数据字典口径）。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("Archery 实例名"),
					"dbName":       mcpStringProperty("数据库名"),
					"tbName":       mcpStringProperty("表名"),
				}, []string{"instanceName", "dbName", "tbName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPTableSchema,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_table_dictionary",
				Description: "返回整库的数据字典：表名与中文注释，以及注释是否可用（缺少数据字典菜单权限时只有表名）。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("Archery 实例名"),
					"dbName":       mcpStringProperty("数据库名"),
					"dbType":       mcpStringProperty("数据库类型，如 mysql；留空按实例默认"),
				}, []string{"instanceName", "dbName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPTableDictionary,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_run_query",
				Description: "在指定实例与数据库上执行单条只读 SQL（SELECT/SHOW/DESC/EXPLAIN/WITH），返回 Markdown 表格。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("Archery 实例名"),
					"dbName":       mcpStringProperty("数据库名"),
					"sql":          mcpStringProperty("单条只读 SQL"),
					"limitNum":     mcpIntegerProperty("返回行数上限，默认 100，最大 1000"),
				}, []string{"instanceName", "dbName", "sql"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPRunQuery,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_query_history",
				Description: "分页查询当前账号在 Archery 上的查询历史（人员、语句、耗时、返回行数）。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceName": mcpStringProperty("按实例过滤，可留空"),
					"dbName":       mcpStringProperty("按数据库过滤，可留空"),
					"search":       mcpStringProperty("按语句/用户等关键字搜索，可留空"),
					"limit":        mcpIntegerProperty("返回条数，默认 20，最大 200"),
					"offset":       mcpIntegerProperty("偏移量，用于翻页"),
				}, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPQueryHistory,
		},
	}
}

// mcpToolsList 对应 mcp/tools：静态清单，与连接状态无关。
func (s *Service) mcpToolsList() any {
	entries := mcpCatalog()
	tools := make([]mcpToolDescriptor, 0, len(entries))
	for _, entry := range entries {
		tools = append(tools, entry.tool)
	}
	return mcpToolsResult{Tools: tools}
}

// mcpCall 对应 mcp/call：参数形如
// {"tool":"archery_run_query","arguments":{...},"lifecycle":{<connection/connect payload>}}。
func (s *Service) mcpCall(ctx context.Context, raw json.RawMessage) (any, *Error) {
	var call struct {
		ConnectionID string          `json:"connectionId"`
		Tool         string          `json:"tool"`
		Arguments    json.RawMessage `json:"arguments"`
		Lifecycle    json.RawMessage `json:"lifecycle"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &call); err != nil {
			return nil, invalidParams("invalid request parameters")
		}
	}

	name := strings.TrimSpace(call.Tool)
	var entry *mcpToolEntry
	for _, candidate := range mcpCatalog() {
		if candidate.tool.Name == name {
			matched := candidate
			entry = &matched
			break
		}
	}
	if entry == nil {
		return nil, &Error{Code: -32602, Kind: "invalid_tool", Message: "invalid_tool: 外部 MCP 未开放工具 " + name}
	}

	arguments := map[string]any{}
	if len(call.Arguments) > 0 {
		if err := json.Unmarshal(call.Arguments, &arguments); err != nil {
			return nil, invalidParams("invalid tool arguments")
		}
	}

	request, requestErr := s.mcpRequest(ctx, call.ConnectionID, arguments, call.Lifecycle)
	if requestErr != nil {
		return nil, requestErr
	}

	text, runErr := entry.run(ctx, s, request)
	if runErr != nil {
		return nil, runErr
	}
	return mcpCallResult{Content: []mcpTextContent{{Type: "text", Text: text}}}, nil
}

// mcpRequest 把工具参数翻译成既有 RPC 方法的入参，并在必要时用 lifecycle 自建会话：
// 外部客户端（Claude/Cursor 等）通常没有打开过 DBX 工作台，不能要求用户先手动连接。
func (s *Service) mcpRequest(ctx context.Context, connectionID string, arguments map[string]any, lifecycle json.RawMessage) (Request, *Error) {
	request := mcpArgsToRequest(arguments)
	if strings.TrimSpace(request.ConnectionID) == "" {
		request.ConnectionID = strings.TrimSpace(connectionID)
	}

	var bootstrap *Request
	if len(lifecycle) > 0 {
		var payload Request
		if err := json.Unmarshal(lifecycle, &payload); err != nil {
			return Request{}, invalidParams("invalid lifecycle payload")
		}
		if strings.TrimSpace(payload.ConnectionID) == "" {
			payload.ConnectionID = strings.TrimSpace(payload.Connection.ID)
		}
		bootstrap = &payload
	}
	if request.ConnectionID == "" && bootstrap != nil {
		request.ConnectionID = bootstrap.ConnectionID
	}
	if request.ConnectionID == "" {
		if onlyID, _ := s.onlySession(); onlyID != "" {
			request.ConnectionID = onlyID
		}
	}
	if request.ConnectionID == "" {
		return Request{}, &Error{
			Code:    -32000,
			Kind:    "not_connected",
			Message: "not_connected: 无法确定连接（未建立或多连接并存），请从 DBX 重新打开该连接",
		}
	}

	if !s.hasSession(request.ConnectionID) && bootstrap != nil {
		bootstrap.ConnectionID = request.ConnectionID
		if _, connectErr := s.connect(ctx, *bootstrap); connectErr != nil {
			return Request{}, connectErr
		}
	}
	return request, nil
}

func (s *Service) hasSession(connectionID string) bool {
	trimmed := strings.TrimSpace(connectionID)
	if trimmed == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[trimmed] != nil
}

func mcpArgsToRequest(arguments map[string]any) Request {
	return Request{
		ConnectionID: argString(arguments, "connectionId"),
		InstanceName: argString(arguments, "instanceName"),
		DBName:       argString(arguments, "dbName"),
		DBType:       argString(arguments, "dbType"),
		TBName:       argString(arguments, "tbName"),
		SQLContent:   argString(arguments, "sql"),
		LimitNum:     argInt(arguments, "limitNum"),
		Search:       argString(arguments, "search"),
		Limit:        argInt(arguments, "limit"),
		Offset:       argInt(arguments, "offset"),
	}
}

func argString(arguments map[string]any, key string) string {
	value, ok := arguments[key]
	if !ok {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}

func argInt(arguments map[string]any, key string) int {
	value, ok := arguments[key]
	if !ok {
		return 0
	}
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return int(parsed)
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return parsed
		}
	}
	return 0
}

// ---- 工具实现：全部复用既有 RPC 方法，不重写业务逻辑 ----

func runMCPListInstances(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.instances(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "instances"))
}

func runMCPListDatabases(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.InstanceName) == "" {
		return "", invalidParams("instanceName is required")
	}
	request.ResourceType = "database"
	result, rpcErr := service.resources(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "resources"))
}

func runMCPListTables(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.InstanceName) == "" {
		return "", invalidParams("instanceName is required")
	}
	if strings.TrimSpace(request.DBName) == "" {
		return "", invalidParams("dbName is required")
	}
	request.ResourceType = "table"
	result, rpcErr := service.resources(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "resources"))
}

func runMCPTableSchema(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.InstanceName) == "" {
		return "", invalidParams("instanceName is required")
	}
	if strings.TrimSpace(request.DBName) == "" {
		return "", invalidParams("dbName is required")
	}
	if strings.TrimSpace(request.TBName) == "" {
		return "", invalidParams("tbName is required")
	}
	result, rpcErr := service.tableMeta(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "meta"))
}

func runMCPTableDictionary(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.InstanceName) == "" {
		return "", invalidParams("instanceName is required")
	}
	if strings.TrimSpace(request.DBName) == "" {
		return "", invalidParams("dbName is required")
	}
	result, rpcErr := service.dictTables(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPRunQuery(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.InstanceName) == "" {
		return "", invalidParams("instanceName is required")
	}
	if strings.TrimSpace(request.DBName) == "" {
		return "", invalidParams("dbName is required")
	}
	if strings.TrimSpace(request.SQLContent) == "" {
		return "", invalidParams("sql is required")
	}
	if gateErr := mcpReadOnlySQL(request.SQLContent); gateErr != nil {
		return "", gateErr
	}

	switch {
	case request.LimitNum <= 0:
		request.LimitNum = mcpLimitDefault
	case request.LimitNum > mcpLimitMax:
		request.LimitNum = mcpLimitMax
	}

	result, rpcErr := service.query(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	queryResult, ok := mcpResultField(result, "result").(*archery.QueryResult)
	if !ok {
		return "", &Error{Code: -32000, Kind: "internal", Message: "internal: 查询结果类型异常"}
	}
	return mcpQueryMarkdown(queryResult), nil
}

func runMCPQueryHistory(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.queryLogs(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "page"))
}

func mcpResultField(result any, key string) any {
	payload, ok := result.(map[string]any)
	if !ok {
		return nil
	}
	return payload[key]
}

func mcpJSONText(value any) (string, *Error) {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", &Error{Code: -32000, Kind: "internal", Message: "internal: 结果序列化失败"}
	}
	return string(encoded), nil
}

// mcpReadOnlySQL 是外部暴露的硬闸门：只放行单条只读语句。
// 宿主对 readOnlyHint=true 的调用不做人工确认，所以这里必须自己挡住写操作与多语句。
func mcpReadOnlySQL(sql string) *Error {
	statement := stripLeadingSQLComments(sql)
	if statement == "" {
		return &Error{Code: -32000, Kind: "read_only_sql", Message: "read_only_sql: 外部 MCP 只允许只读语句"}
	}
	if index := strings.Index(statement, ";"); index >= 0 && strings.TrimSpace(statement[index+1:]) != "" {
		return &Error{Code: -32000, Kind: "read_only_sql", Message: "read_only_sql: 外部 MCP 只允许单条只读语句"}
	}

	end := len(statement)
	for index := 0; index < len(statement); index++ {
		char := statement[index]
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') {
			continue
		}
		end = index
		break
	}
	keyword := strings.ToLower(statement[:end])
	if _, ok := mcpReadOnlyKeywords[keyword]; !ok {
		return &Error{
			Code:    -32000,
			Kind:    "read_only_sql",
			Message: "read_only_sql: 外部 MCP 只允许 SELECT/SHOW/DESC/EXPLAIN/WITH 单条语句，收到 " + strings.ToUpper(keyword),
		}
	}
	return nil
}

var mcpReadOnlyKeywords = map[string]struct{}{
	"select":   {},
	"show":     {},
	"desc":     {},
	"describe": {},
	"explain":  {},
	"with":     {},
}

// stripLeadingSQLComments 去掉语句前的 -- / # / /* */ 注释，用于识别首个关键字。
func stripLeadingSQLComments(sql string) string {
	rest := strings.TrimSpace(sql)
	for {
		switch {
		case strings.HasPrefix(rest, "--"), strings.HasPrefix(rest, "#"):
			index := strings.IndexByte(rest, '\n')
			if index < 0 {
				return ""
			}
			rest = strings.TrimSpace(rest[index+1:])
		case strings.HasPrefix(rest, "/*"):
			index := strings.Index(rest, "*/")
			if index < 0 {
				return ""
			}
			rest = strings.TrimSpace(rest[index+2:])
		default:
			return rest
		}
	}
}

// mcpQueryMarkdown 把查询结果渲染成 Markdown 表格：模型对表格的解析最稳，
// 同时把行数与耗时放在结尾，避免模型把元信息当成数据行。
func mcpQueryMarkdown(result *archery.QueryResult) string {
	var builder strings.Builder
	headers := make([]string, len(result.Columns))
	separators := make([]string, len(result.Columns))
	for index, column := range result.Columns {
		headers[index] = mcpEscapeCell(column)
		separators[index] = "---"
	}
	builder.WriteString("| " + strings.Join(headers, " | ") + " |\n")
	builder.WriteString("| " + strings.Join(separators, " | ") + " |\n")
	for _, row := range result.Rows {
		cells := make([]string, len(headers))
		for index := range headers {
			if index < len(row) {
				cells[index] = mcpCellText(row[index])
			}
		}
		builder.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}

	rowCount := result.RowCount
	if rowCount < len(result.Rows) {
		rowCount = len(result.Rows)
	}
	fmt.Fprintf(&builder, "\nRows: %d · Elapsed: %d ms", rowCount, result.ElapsedMS)
	if result.Masked {
		builder.WriteString(" · Masked: 结果已按脱敏规则遮蔽")
	}
	return builder.String()
}

func mcpCellText(value any) string {
	if value == nil {
		return "NULL"
	}
	if text, ok := value.(string); ok {
		return mcpEscapeCell(text)
	}
	return mcpEscapeCell(fmt.Sprint(value))
}

// mcpEscapeCell 保证单元格不会把 Markdown 表格撑破。
func mcpEscapeCell(value string) string {
	return strings.NewReplacer("|", "\\|", "\r\n", " ", "\n", " ", "\r", " ").Replace(value)
}
