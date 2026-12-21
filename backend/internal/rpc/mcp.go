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
// 只读工具（元数据、查询、工单读取）免审批；工单写工具由 manifest 的 access 声明控制宿主审批，
// 其中会真正改数据库的工具还要在 sidecar 侧拦截 read_only 连接（mcp/call 绕过 Handle 的写守卫）。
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
	// requiresDBWrite 标记会真正改数据库的工具：mcp/call 不经过 Handle，
	// 必须在这里补上 read_only 连接拦截，避免外部客户端绕过插件的只读模式。
	requiresDBWrite bool
}

func mcpStringProperty(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func mcpIntegerProperty(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func mcpBoolProperty(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func mcpStringListProperty(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"items":       map[string]any{"type": "string"},
		"description": description,
	}
}

// mcpAnnotations 用于只读工具：宿主对 readOnlyHint=true 的调用不弹审批。
func mcpAnnotations() map[string]any {
	return map[string]any{"readOnlyHint": true, "idempotentHint": true, "openWorldHint": false}
}

// mcpWriteAnnotations 用于写工具。宿主会以 manifest 的 access 为准覆写提示，
// 这里如实声明副作用，避免内置 AI 助手把写工具当成免审批调用。
func mcpWriteAnnotations(destructive bool) map[string]any {
	return map[string]any{
		"readOnlyHint":    false,
		"destructiveHint": destructive,
		"idempotentHint":  false,
		"openWorldHint":   true,
	}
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
		{
			tool: mcpToolDescriptor{
				Name:        "archery_list_workflows",
				Description: "分页查询 SQL 上线工单；可按关键字、状态、实例 ID、资源组 ID 与日期筛选，audit=true 只看待我审核的工单。",
				InputSchema: mcpToolSchema(map[string]any{
					"search":     mcpStringProperty("工单标题或 SQL 关键字，可留空"),
					"status":     mcpStringProperty("工单状态，如 workflow_manreviewing，可留空"),
					"instanceId": mcpIntegerProperty("实例 ID，可用 archery_workflow_query_options 查询，可留空"),
					"groupId":    mcpIntegerProperty("资源组 ID，可留空"),
					"startDate":  mcpStringProperty("开始日期，可留空"),
					"endDate":    mcpStringProperty("结束日期，可留空"),
					"audit":      mcpBoolProperty("只返回待我审核的工单，默认 false"),
					"limit":      mcpIntegerProperty("返回条数，默认 20，最大 200"),
					"offset":     mcpIntegerProperty("偏移量，用于翻页"),
				}, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPListWorkflows,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_detail",
				Description: "返回单个 SQL 上线工单的详情，包括 SQL、状态、审批与执行信息。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("SQL 上线工单 ID"),
				}, []string{"workflowId"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowDetail,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_log",
				Description: "分页返回 SQL 上线工单的操作日志。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId":   mcpIntegerProperty("SQL 上线工单 ID"),
					"workflowType": mcpIntegerProperty("工单类型，SQL 上线为 2；可留空"),
				}, []string{"workflowId"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowLog,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_todos",
				Description: "分页查询当前账号的待我审核审批记录；关键字可匹配标题、编号或申请人。",
				InputSchema: mcpToolSchema(map[string]any{
					"search":       mcpStringProperty("关键字，匹配标题/工单编号/申请人，可留空"),
					"workflowType": mcpIntegerProperty("工单类型，SQL 上线为 2；可留空"),
					"auditId":      mcpIntegerProperty("审批记录号，精确匹配；可留空"),
					"applicant":    mcpStringProperty("申请人，模糊匹配；可留空"),
					"createdFrom":  mcpStringProperty("创建时间起日 YYYY-MM-DD，可留空"),
					"createdTo":    mcpStringProperty("创建时间止日 YYYY-MM-DD，可留空"),
					"limit":        mcpIntegerProperty("返回条数，默认 20，最大 200"),
					"offset":       mcpIntegerProperty("偏移量，用于翻页"),
				}, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowTodos,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_query_options",
				Description: "返回 SQL 上线工单列表可用的实例与资源组下拉数据。",
				InputSchema: mcpToolSchema(nil, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowQueryOptions,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_group_options",
				Description: "返回指定资源组下支持上线的实例与 SQL 上线审批流，用于提交工单前选参数。",
				InputSchema: mcpToolSchema(map[string]any{
					"groupName": mcpStringProperty("资源组名称"),
				}, []string{"groupName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowGroupOptions,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_sql_check",
				Description: "提交前检测 SQL（Inception 口径），返回错误数、警告数与明细；不执行 SQL。",
				InputSchema: mcpToolSchema(map[string]any{
					"instanceId": mcpIntegerProperty("实例 ID"),
					"dbName":     mcpStringProperty("数据库名"),
					"sql":        mcpStringProperty("待检测的 SQL 文本"),
				}, []string{"instanceId", "dbName", "sql"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPSQLCheck,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_rollback_sql",
				Description: "返回 SQL 上线工单可用的回滚语句，不提交新工单。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("SQL 上线工单 ID"),
				}, []string{"workflowId"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPWorkflowRollbackSQL,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_submit",
				Description: "提交新的 SQL 上线工单，返回工单 ID。此工具会向 Archery 写入工单，可能需要宿主审批。",
				InputSchema: mcpToolSchema(map[string]any{
					"title":        mcpStringProperty("工单标题，最多 50 字"),
					"groupId":      mcpIntegerProperty("资源组 ID"),
					"instanceId":   mcpIntegerProperty("实例 ID"),
					"dbName":       mcpStringProperty("目标数据库名"),
					"sql":          mcpStringProperty("待上线的 SQL 文本"),
					"demandUrl":    mcpStringProperty("需求单链接，可留空"),
					"backup":       mcpBoolProperty("是否备份，默认 false"),
					"runDateStart": mcpStringProperty("允许执行时间窗起点，格式 YYYY-MM-DD HH:mm，可留空"),
					"runDateEnd":   mcpStringProperty("允许执行时间窗终点，格式 YYYY-MM-DD HH:mm，可留空"),
				}, []string{"title", "groupId", "instanceId", "dbName", "sql"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run:             runMCPWorkflowSubmit,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_audit",
				Description: "审核 SQL 上线工单：action=pass 通过，action=reject 驳回（驳回必须带 remark）。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("SQL 上线工单 ID"),
					"action":     mcpStringProperty("审核动作：pass 或 reject"),
					"remark":     mcpStringProperty("审核意见；驳回时必填"),
				}, []string{"workflowId", "action"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run:             runMCPWorkflowAudit,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_execute",
				Description: "执行 SQL 上线工单：mode=auto 平台执行，mode=manual 确认线下已执行。高风险调用，通常需要人工确认。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("SQL 上线工单 ID"),
					"mode":       mcpStringProperty("执行方式：auto 或 manual"),
				}, []string{"workflowId", "mode"}),
				Annotations: mcpWriteAnnotations(true),
			},
			run:             runMCPWorkflowExecute,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_schedule",
				Description: "为 SQL 上线工单设置定时执行时间。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("SQL 上线工单 ID"),
					"runDate":    mcpStringProperty("执行时间，格式 YYYY-MM-DD HH:mm"),
				}, []string{"workflowId", "runDate"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run:             runMCPWorkflowSchedule,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_alter_run_date",
				Description: "修改 SQL 上线工单的可执行时间窗；两端同时留空表示清空为无限制。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId":   mcpIntegerProperty("SQL 上线工单 ID"),
					"runDateStart": mcpStringProperty("时间窗起点，格式 YYYY-MM-DD HH:mm；与终点同时留空表示清空"),
					"runDateEnd":   mcpStringProperty("时间窗终点，格式 YYYY-MM-DD HH:mm；与起点同时留空表示清空"),
				}, []string{"workflowId"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run:             runMCPWorkflowAlterRunDate,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_workflow_rollback_submit",
				Description: "用原工单的回滚语句新建一个 SQL 上线工单，返回新工单 ID。组/实例/库锁定为原工单的值。",
				InputSchema: mcpToolSchema(map[string]any{
					"workflowId": mcpIntegerProperty("原 SQL 上线工单 ID"),
					"title":      mcpStringProperty("回滚工单标题，最多 100 字"),
					"groupId":    mcpIntegerProperty("可选，必须与原工单的资源组一致"),
					"instanceId": mcpIntegerProperty("可选，必须与原工单的实例一致"),
					"dbName":     mcpStringProperty("可选，必须与原工单的数据库一致"),
				}, []string{"workflowId", "title"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run:             runMCPWorkflowRollbackSubmit,
			requiresDBWrite: true,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_list_privileges",
				Description: "分页查询查询权限申请工单；mine=true 时改为查询当前账号已获得的权限清单。",
				InputSchema: mcpToolSchema(map[string]any{
					"search": mcpStringProperty("关键字，可留空"),
					"mine":   mcpBoolProperty("查我的权限清单而非申请列表，默认 false"),
					"limit":  mcpIntegerProperty("返回条数，默认 20，最大 200"),
					"offset": mcpIntegerProperty("偏移量，用于翻页"),
				}, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPListPrivileges,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_detail",
				Description: "返回单个查询权限申请工单的详情。",
				InputSchema: mcpToolSchema(map[string]any{
					"applyId": mcpIntegerProperty("权限申请工单 ID"),
				}, []string{"applyId"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPPrivilegeDetail,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_options",
				Description: "返回查询权限申请可选的资源组。",
				InputSchema: mcpToolSchema(nil, nil),
				Annotations: mcpAnnotations(),
			},
			run: runMCPPrivilegeOptions,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_instances",
				Description: "返回指定资源组下可申请查询权限的实例。",
				InputSchema: mcpToolSchema(map[string]any{
					"groupName": mcpStringProperty("资源组名称"),
				}, []string{"groupName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPPrivilegeInstances,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_auditors",
				Description: "返回指定资源组的查询权限审批流。",
				InputSchema: mcpToolSchema(map[string]any{
					"groupName": mcpStringProperty("资源组名称"),
				}, []string{"groupName"}),
				Annotations: mcpAnnotations(),
			},
			run: runMCPPrivilegeAuditors,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_apply",
				Description: "提交查询权限申请工单；只写 Archery 平台工单，不修改数据库。privType=1 库级需 dbList，privType=2 表级需 dbName 与 tableList。",
				InputSchema: mcpToolSchema(map[string]any{
					"title":        mcpStringProperty("申请标题"),
					"groupName":    mcpStringProperty("资源组名称"),
					"instanceName": mcpStringProperty("实例名称"),
					"privType":     mcpIntegerProperty("权限类型：1 库级，2 表级"),
					"dbName":       mcpStringProperty("数据库名；表级权限必填"),
					"dbList":       mcpStringListProperty("数据库列表；库级权限必填"),
					"tableList":    mcpStringListProperty("数据表列表；表级权限必填"),
					"validDate":    mcpStringProperty("权限有效期"),
					"limitNum":     mcpIntegerProperty("查询行数上限，必须为正数"),
				}, []string{"title", "groupName", "instanceName", "privType", "validDate", "limitNum"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run: runMCPPrivilegeApply,
		},
		{
			tool: mcpToolDescriptor{
				Name:        "archery_privilege_audit",
				Description: "审核查询权限申请：auditStatus=1 通过，auditStatus=2 终止。",
				InputSchema: mcpToolSchema(map[string]any{
					"applyId":     mcpIntegerProperty("权限申请工单 ID"),
					"auditStatus": mcpIntegerProperty("审核结果：1 通过，2 终止"),
					"auditRemark": mcpStringProperty("审核意见，可留空"),
				}, []string{"applyId", "auditStatus"}),
				Annotations: mcpWriteAnnotations(false),
			},
			run: runMCPPrivilegeAudit,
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
	// 必须补在 mcpRequest 之后：连接可能刚由 lifecycle 自建。
	if entry.requiresDBWrite {
		client, sessionErr := s.session(request.ConnectionID)
		if sessionErr != nil {
			return nil, sessionErr
		}
		if client.ReadOnly() {
			return nil, &Error{Code: -32000, Kind: "read_only", Message: "read_only: 当前连接处于只读模式，已阻止外部 MCP 写操作"}
		}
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
	sql := argString(arguments, "sql")
	return Request{
		ConnectionID: argString(arguments, "connectionId"),
		InstanceName: argString(arguments, "instanceName"),
		InstanceID:   argInt(arguments, "instanceId"),
		DBName:       argString(arguments, "dbName"),
		DBType:       argString(arguments, "dbType"),
		TBName:       argString(arguments, "tbName"),
		SQLContent:   sql,
		SQLText:      sql,
		LimitNum:     argInt(arguments, "limitNum"),
		Search:       argString(arguments, "search"),
		Applicant:    argString(arguments, "applicant"),
		CreatedFrom:  argString(arguments, "createdFrom"),
		CreatedTo:    argString(arguments, "createdTo"),
		Limit:        argInt(arguments, "limit"),
		Offset:       argInt(arguments, "offset"),
		StartDate:    argString(arguments, "startDate"),
		EndDate:      argString(arguments, "endDate"),
		ApplyID:      int64(argInt(arguments, "applyId")),
		AuditID:      int64(argInt(arguments, "auditId")),
		WorkflowID:   int64(argInt(arguments, "workflowId")),
		WorkflowType: argInt(arguments, "workflowType"),
		Title:        argString(arguments, "title"),
		GroupName:    argString(arguments, "groupName"),
		PrivType:     argInt(arguments, "privType"),
		DBList:       argStringList(arguments, "dbList"),
		TableList:    argStringList(arguments, "tableList"),
		ValidDate:    argString(arguments, "validDate"),
		Status:       argString(arguments, "status"),
		GroupID:      argInt(arguments, "groupId"),
		AuditStatus:  argInt(arguments, "auditStatus"),
		Audit:        argBool(arguments, "audit") || argBool(arguments, "mine"),
		Action:       argString(arguments, "action"),
		Mode:         argString(arguments, "mode"),
		RunDate:      argString(arguments, "runDate"),
		RunDateStart: argString(arguments, "runDateStart"),
		RunDateEnd:   argString(arguments, "runDateEnd"),
		Backup:       argBool(arguments, "backup"),
		DemandURL:    argString(arguments, "demandUrl"),
		AuditRemark:  argString(arguments, "auditRemark"),
		Remark:       argString(arguments, "remark"),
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

func argBool(arguments map[string]any, key string) bool {
	value, ok := arguments[key]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case json.Number:
		parsed, err := strconv.ParseFloat(string(typed), 64)
		return err == nil && parsed != 0
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return err == nil && parsed
	}
	return false
}

// argStringList 兼容 JSON 数组与逗号分隔字符串，避免模型把列表传成其中一种时静默丢失。
func argStringList(arguments map[string]any, key string) []string {
	value, ok := arguments[key]
	if !ok {
		return nil
	}
	switch typed := value.(type) {
	case []string:
		return cleanMCPStrings(typed)
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
		return cleanMCPStrings(values)
	case string:
		return cleanMCPStrings(strings.Split(typed, ","))
	}
	return nil
}

func cleanMCPStrings(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if text := strings.TrimSpace(value); text != "" {
			cleaned = append(cleaned, text)
		}
	}
	return cleaned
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

func runMCPListWorkflows(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflows(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "page"))
}

func runMCPWorkflowDetail(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowDetail(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "detail"))
}

func runMCPWorkflowLog(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.workflowLog(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "page"))
}

func runMCPWorkflowTodos(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.workflowTodos(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "page"))
}

func runMCPWorkflowQueryOptions(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowOptions(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowGroupOptions(ctx context.Context, service *Service, request Request) (string, *Error) {
	if strings.TrimSpace(request.GroupName) == "" {
		return "", invalidParams("groupName is required")
	}
	targets, rpcErr := service.sqlWorkflowTargets(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	auditors, rpcErr := service.sqlWorkflowAuditors(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(map[string]any{
		"instances":       mcpResultField(targets, "instances"),
		"auditors":        mcpResultField(auditors, "auditors"),
		"auditorsDisplay": mcpResultField(auditors, "auditorsDisplay"),
	})
}

func runMCPSQLCheck(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowCheck(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowRollbackSQL(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowRollback(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowSubmit(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowSubmit(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowAudit(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowAudit(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowExecute(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowExecute(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowSchedule(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowSchedule(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowAlterRunDate(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowAlterRunDate(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPWorkflowRollbackSubmit(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.sqlWorkflowRollbackSubmit(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPListPrivileges(ctx context.Context, service *Service, request Request) (string, *Error) {
	var result any
	var rpcErr *Error
	if request.Audit {
		result, rpcErr = service.myPrivileges(ctx, request)
	} else {
		result, rpcErr = service.privileges(ctx, request)
	}
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "page"))
}

func runMCPPrivilegeDetail(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeDetail(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "detail"))
}

func runMCPPrivilegeOptions(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeOptions(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPPrivilegeInstances(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeInstances(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(mcpResultField(result, "instances"))
}

func runMCPPrivilegeAuditors(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeAuditors(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPPrivilegeApply(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeApply(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
}

func runMCPPrivilegeAudit(ctx context.Context, service *Service, request Request) (string, *Error) {
	result, rpcErr := service.privilegeAudit(ctx, request)
	if rpcErr != nil {
		return "", rpcErr
	}
	return mcpJSONText(result)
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
	// MySQL/MariaDB 的可执行注释会被服务端当作 SQL 执行，不能按普通注释跳过；
	// 检测走词法扫描，避免误伤字符串字面量里的相同文本。
	if _, execComment := mcpNormalizeSQLForGate(sql); execComment {
		return mcpReadOnlySQLError("禁止 MySQL/MariaDB 可执行注释 /*! 或 /*M! ... */")
	}
	// 会话级锁函数在引号标识符形态下掩码后变成 ident、短语检查看不见，
	// 必须在掩码前按原始文本匹配（裸名/双引号/反引号）。
	if mcpRawSQLHasSessionLock(sql) {
		return mcpReadOnlySQLError("外部 MCP 只读语句禁止会话级锁函数（不随语句结束释放）")
	}
	statement := stripLeadingSQLComments(sql)
	if statement == "" {
		return mcpReadOnlySQLError("外部 MCP 只允许只读语句")
	}
	// 先按 SQL 词法做字符串/标识符/注释掩码再找 ;，
	// 避免 'a;b'、$$a;b$$ 等字面量被当成多语句。
	masked, _ := mcpNormalizeSQLForGate(statement)
	if index := strings.Index(masked, ";"); index >= 0 && strings.TrimSpace(masked[index+1:]) != "" {
		return mcpReadOnlySQLError("外部 MCP 只允许单条只读语句")
	}

	tokens := mcpSQLGateTokens(masked)
	keywordIndex := -1
	for index := range tokens {
		if tokens[index].kind == 'w' {
			keywordIndex = index
			break
		}
	}
	if keywordIndex < 0 {
		return mcpReadOnlySQLError("外部 MCP 只允许只读语句")
	}
	// 括号前缀 (SELECT 1) 也是合法只读形态，首个词才是命令词；写语句由后续判定拦截。
	keyword := tokens[keywordIndex].text
	if _, ok := mcpReadOnlyKeywords[keyword]; !ok {
		return mcpReadOnlySQLError("外部 MCP 只允许 SELECT/SHOW/DESC/EXPLAIN/WITH 单条语句，收到 " + strings.ToUpper(keyword))
	}
	for index, token := range tokens {
		if token.kind != 'w' {
			continue
		}
		if _, blocked := mcpNonReadOnlySQLWords[token.text]; !blocked {
			continue
		}
		// 后面紧跟 ( 的是函数调用（如 REPLACE()/INSERT() 这类只读字符串函数），
		// 真正的写语句仍会被首关键字白名单或短语判定拦住。
		if index+1 < len(tokens) && tokens[index+1].kind == '(' {
			continue
		}
		return mcpReadOnlySQLError("外部 MCP 只读语句禁止 " + strings.ToUpper(token.text))
	}
	for _, phrase := range mcpNonReadOnlySQLPhrases {
		if mcpSQLHasPhrase(tokens, phrase...) {
			return mcpReadOnlySQLError("外部 MCP 只读语句禁止 " + strings.ToUpper(strings.Join(phrase, " ")))
		}
	}
	// PostgreSQL 的 EXPLAIN ANALYZE 会真实执行 CREATE TABLE AS / CREATE MATERIALIZED
	// VIEW AS 建表；create 不能列入词级黑名单（会误伤 SHOW CREATE TABLE），只拦该组合。
	// 无 ANALYZE 的 EXPLAIN ... 只出计划不执行，保持放行。
	if keyword == "explain" && mcpTokensContainWord(tokens, "analyze") && mcpTokensContainWord(tokens, "create") {
		return mcpReadOnlySQLError("EXPLAIN ANALYZE 不允许 CREATE 语句（PostgreSQL 会真实执行建表）")
	}
	if keyword == "with" && mcpWithFinalSQLKeyword(tokens, keywordIndex) != "select" {
		return mcpReadOnlySQLError("WITH 语句只允许以 SELECT 收尾")
	}
	return nil
}

func mcpReadOnlySQLError(detail string) *Error {
	return &Error{Code: -32000, Kind: "read_only_sql", Message: "read_only_sql: " + detail}
}

var mcpReadOnlyKeywords = map[string]struct{}{
	"select":   {},
	"show":     {},
	"desc":     {},
	"describe": {},
	"explain":  {},
	"with":     {},
}

// mcpNonReadOnlySQLWords 覆盖借只读关键字开头、实际带写或加锁语义的词。
// 不列 create/grant，避免误伤 SHOW CREATE TABLE / SHOW GRANTS 等只读语句。
var mcpNonReadOnlySQLWords = map[string]struct{}{
	"insert":   {},
	"update":   {},
	"delete":   {},
	"replace":  {},
	"merge":    {},
	"drop":     {},
	"alter":    {},
	"truncate": {},
	"call":     {},
	"set":      {},
	"load":     {},
	"into":     {},
	"lock":     {},
}

// mcpNonReadOnlySQLPhrases 覆盖跨词写/加锁语义；锁函数单元素短语作为裸名兜底，
// 引号标识符形态由掩码前的 mcpRawSQLHasSessionLock 处理。
var mcpNonReadOnlySQLPhrases = [][]string{
	{"into", "outfile"},
	{"into", "dumpfile"},
	{"for", "update"},
	{"for", "share"},
	{"for", "key", "share"},
	{"lock", "in", "share", "mode"},
	{"get_lock"},
	{"pg_advisory_lock"},
	{"pg_try_advisory_lock"},
}

type sqlGateToken struct {
	text  string
	kind  byte // 'w' 单词，'(' / ')' / ',' 标点
	depth int
}

// mcpIsMySQLDashCommentStart 按 MySQL 词法判断 "--" 是否行注释：
// 第二个连字符后必须紧跟空白或控制字符，否则 "--1" 会被解析成 "- -1"。
func mcpIsMySQLDashCommentStart(sql string) bool {
	return len(sql) >= 3 && sql[0] == '-' && sql[1] == '-' && (sql[2] <= ' ' || sql[2] == 0x7f)
}

// mcpNormalizeSQLForGate 按 PG/MySQL 词法把字符串、标识符、注释掩成占位词；
// 第二个返回值报告是否在 SQL 语境遇到 /*! 或 /*M! 可执行注释。
// PG 词法：普通字符串只认 '' 双写（反斜杠是普通字符），仅 E'...' 认反斜杠转义；
// 支持 $$...$$ 与 $tag$...$tag$；引号标识符只认双写引号，不认反斜杠。
func mcpNormalizeSQLForGate(sql string) (string, bool) {
	var builder strings.Builder
	for index := 0; index < len(sql); {
		char := sql[index]
		switch {
		case mcpIsMySQLDashCommentStart(sql[index:]) || char == '#':
			for index < len(sql) && sql[index] != '\n' {
				builder.WriteByte(' ')
				index++
			}
		case strings.HasPrefix(sql[index:], "/*"):
			if strings.HasPrefix(sql[index:], "/*!") || strings.HasPrefix(sql[index:], "/*M!") {
				return builder.String(), true
			}
			end := strings.Index(sql[index:], "*/")
			if end < 0 {
				return builder.String(), false
			}
			builder.WriteString(strings.Repeat(" ", end+2))
			index += end + 2
		case char == '\'':
			// E'...'（PG escape string）：E 紧邻引号且前面是词边界才认反斜杠。
			escape := index > 0 && (sql[index-1] == 'E' || sql[index-1] == 'e') &&
				(index == 1 || !mcpIsSQLWordPart(sql[index-2]))
			builder.WriteString(" str ")
			index = mcpSkipSQLQuoted(sql, index+1, char, escape)
		case char == '"' || char == '`':
			builder.WriteString(" ident ")
			index = mcpSkipSQLQuoted(sql, index+1, char, false)
		case char == '$':
			if end := mcpDollarQuoteEnd(sql, index); end > 0 {
				builder.WriteString(" str ")
				index = end
				break
			}
			builder.WriteByte(char)
			index++
		default:
			builder.WriteByte(char)
			index++
		}
	}
	return builder.String(), false
}

// mcpSkipSQLQuoted 返回引号闭合后的下标；双写引号为转义，
// escape 仅对 PG 的 E'...' 为真（反斜杠转义下一个字符）。
func mcpSkipSQLQuoted(sql string, index int, quote byte, escape bool) int {
	for index < len(sql) {
		if escape && sql[index] == '\\' && index+1 < len(sql) {
			index += 2
			continue
		}
		if sql[index] == quote {
			if index+1 < len(sql) && sql[index+1] == quote {
				index += 2
				continue
			}
			return index + 1
		}
		index++
	}
	return len(sql)
}

// mcpDollarQuoteEnd 识别 $tag$...$tag$（tag 可空），返回结束后的下标；非起始返回 -1。
func mcpDollarQuoteEnd(sql string, start int) int {
	index := start + 1
	if index >= len(sql) {
		return -1
	}
	var tag string
	if sql[index] == '$' {
		index++
		tag = sql[start:index] // "$$"
	} else {
		if !mcpIsSQLWordStart(sql[index]) {
			return -1
		}
		index++
		for index < len(sql) && sql[index] != '$' && (mcpIsSQLWordStart(sql[index]) ||
			(sql[index] >= '0' && sql[index] <= '9')) {
			index++
		}
		if index >= len(sql) || sql[index] != '$' {
			return -1
		}
		index++
		tag = sql[start:index] // "$tag$"
	}
	close := strings.Index(sql[index:], tag)
	if close < 0 {
		return len(sql)
	}
	return index + close + len(tag)
}

// mcpSessionLockFunctions 是会话级锁函数（不随语句结束释放）；shared 变体同样持锁。
var mcpSessionLockFunctions = []string{
	"get_lock",
	"pg_advisory_lock",
	"pg_try_advisory_lock",
	"pg_advisory_lock_shared",
	"pg_try_advisory_lock_shared",
}

// mcpRawSQLHasSessionLock 在掩码前的原始 SQL 上识别锁函数调用，
// 兼容裸名、双引号与反引号标识符（掩码后变成 ident，短语检查看不见）。
func mcpRawSQLHasSessionLock(sql string) bool {
	lower := strings.ToLower(sql)
	for _, name := range mcpSessionLockFunctions {
		for _, form := range []string{name, `"` + name + `"`, "`" + name + "`"} {
			for offset := 0; offset < len(lower); {
				idx := strings.Index(lower[offset:], form)
				if idx < 0 {
					break
				}
				start := offset + idx
				end := start + len(form)
				after := end
				for after < len(sql) && (sql[after] == ' ' || sql[after] == '\t' || sql[after] == '\n' || sql[after] == '\r') {
					after++
				}
				if after < len(sql) && sql[after] == '(' {
					// 裸名要求词边界，避免匹配 my_pg_advisory_lock 之类的标识符。
					if form == name && ((start > 0 && mcpIsSQLWordPart(lower[start-1])) ||
						(end < len(sql) && mcpIsSQLWordPart(lower[end]))) {
						offset = end
						continue
					}
					return true
				}
				offset = end
			}
		}
	}
	return false
}

func mcpSQLGateTokens(sql string) []sqlGateToken {
	normalized, _ := mcpNormalizeSQLForGate(sql)
	tokens := make([]sqlGateToken, 0, 32)
	depth := 0
	for index := 0; index < len(normalized); {
		char := normalized[index]
		switch {
		case mcpIsSQLWordStart(char):
			end := index + 1
			for end < len(normalized) && mcpIsSQLWordPart(normalized[end]) {
				end++
			}
			tokens = append(tokens, sqlGateToken{text: strings.ToLower(normalized[index:end]), kind: 'w', depth: depth})
			index = end
		case char == '(':
			tokens = append(tokens, sqlGateToken{kind: '(', depth: depth})
			depth++
			index++
		case char == ')':
			if depth > 0 {
				depth--
			}
			tokens = append(tokens, sqlGateToken{kind: ')', depth: depth})
			index++
		case char == ',':
			tokens = append(tokens, sqlGateToken{kind: ',', depth: depth})
			index++
		default:
			index++
		}
	}
	return tokens
}

func mcpIsSQLWordStart(char byte) bool {
	return (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || char == '_'
}

func mcpIsSQLWordPart(char byte) bool {
	return mcpIsSQLWordStart(char) || (char >= '0' && char <= '9') || char == '$'
}

func mcpSQLHasPhrase(tokens []sqlGateToken, phrase ...string) bool {
	for index := 0; index+len(phrase) <= len(tokens); index++ {
		matched := true
		for offset, expected := range phrase {
			token := tokens[index+offset]
			if token.kind != 'w' || token.text != expected {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// mcpTokensContainWord 报告词表中是否包含任一指定词（任意深度，不要求相邻）。
func mcpTokensContainWord(tokens []sqlGateToken, words ...string) bool {
	for _, token := range tokens {
		if token.kind != 'w' {
			continue
		}
		for _, word := range words {
			if token.text == word {
				return true
			}
		}
	}
	return false
}

// mcpWithFinalSQLKeyword 跳过 WITH 的 CTE 定义，返回顶层主语句的首关键字；
// start 是 with 词所在 token 下标（括号前缀形态下 start > 0），
// 「顶层」以 with 词自身深度为基准（(WITH ...) 整体位于子表达式层）。
func mcpWithFinalSQLKeyword(tokens []sqlGateToken, start int) string {
	baseDepth := tokens[start].depth
	index := start + 1
	if index < len(tokens) && tokens[index].kind == 'w' && tokens[index].depth == baseDepth && tokens[index].text == "recursive" {
		index++
	}
	for index < len(tokens) {
		if tokens[index].kind != 'w' || tokens[index].depth != baseDepth {
			return ""
		}
		index++ // CTE 名称
		if index < len(tokens) && tokens[index].kind == '(' && tokens[index].depth == baseDepth {
			index = mcpSkipSQLGroup(tokens, index) // 可选列名
		}
		if index >= len(tokens) || tokens[index].kind != 'w' || tokens[index].depth != baseDepth || tokens[index].text != "as" {
			return ""
		}
		index++
		if index >= len(tokens) || tokens[index].kind != '(' || tokens[index].depth != baseDepth {
			return ""
		}
		index = mcpSkipSQLGroup(tokens, index) // CTE 主体
		if index < len(tokens) && tokens[index].kind == ',' && tokens[index].depth == baseDepth {
			index++
			continue
		}
		if index >= len(tokens) || tokens[index].kind != 'w' || tokens[index].depth != baseDepth {
			return ""
		}
		return tokens[index].text
	}
	return ""
}

func mcpSkipSQLGroup(tokens []sqlGateToken, index int) int {
	level := 0
	for ; index < len(tokens); index++ {
		switch tokens[index].kind {
		case '(':
			level++
		case ')':
			level--
			if level == 0 {
				return index + 1
			}
		}
	}
	return len(tokens)
}

// stripLeadingSQLComments 去掉语句前的 -- / # / /* */ 注释，用于识别首个关键字。
func stripLeadingSQLComments(sql string) string {
	rest := strings.TrimSpace(sql)
	for {
		switch {
		case mcpIsMySQLDashCommentStart(rest), strings.HasPrefix(rest, "#"):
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
