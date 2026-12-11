package rpc

import (
	"testing"
)

func wfSetAuditRows(fake *workflowFake, rows []any) {
	fake.mu.Lock()
	fake.auditRows = rows
	fake.mu.Unlock()
}

func wfAuditRows() []any {
	return []any{
		map[string]any{
			"audit_id":            118,
			"workflow_type":       2,
			"workflow_title":      "DDL - 车辆表结构修改",
			"create_user_display": "廖思源",
			"create_time":         "2026-11-05 10:13:08",
			"current_status":      0,
			"audit_auth_groups":   "1,2",
			"current_audit":       "2",
			"group_name":          "Test-Express",
		},
		map[string]any{
			"audit_id":            117,
			"workflow_type":       1,
			"workflow_title":      "库表权限申请",
			"create_user_display": "喻量",
			"create_time":         "2026-11-04 09:20:00",
			"current_status":      0,
			"audit_auth_groups":   "3",
			"current_audit":       "3",
			"group_name":          "Test-Materials",
		},
		map[string]any{
			"audit_id":            119,
			"workflow_type":       3,
			"workflow_title":      "历史表归档申请",
			"create_user_display": "廖思源",
			"create_time":         "2026-11-03 15:00:00",
			"current_status":      0,
			"audit_auth_groups":   "4",
			"current_audit":       "4",
			"group_name":          "Test-Archive",
		},
	}
}

// 待办列表：字段取自 Archery common/workflow.py::lists 的 values()。
func TestWorkflowTodosParams(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
		"limit":        20,
		"offset":       0,
		"search":       "  车辆 ",
		"workflowType": 2,
	})

	page := wfObject(t, payload["page"])
	if wfNumber(t, page["total"]) != 1 {
		t.Fatalf("total = %v", page["total"])
	}
	rows := wfList(t, page["rows"])
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	row := wfObject(t, rows[0])
	if wfNumber(t, row["auditId"]) != 118 {
		t.Fatalf("auditId = %v", row["auditId"])
	}
	if wfNumber(t, row["workflowType"]) != 2 {
		t.Fatalf("workflowType = %v", row["workflowType"])
	}
	if row["title"] != "DDL - 车辆表结构修改" {
		t.Fatalf("title = %v", row["title"])
	}
	if row["applicant"] != "廖思源" {
		t.Fatalf("applicant = %v", row["applicant"])
	}
	if row["createTime"] != "2026-11-05 10:13:08" {
		t.Fatalf("createTime = %v", row["createTime"])
	}
	if wfNumber(t, row["status"]) != 0 {
		t.Fatalf("status = %v", row["status"])
	}
	if row["groupName"] != "Test-Express" {
		t.Fatalf("groupName = %v", row["groupName"])
	}

	form := fake.Form("/workflow/list/")
	if form == nil {
		t.Fatal("expected /workflow/list/ to be called")
	}
	// 关键字改为跨字段匹配后走全量扫描：服务端 search 留空，分页由扫描页接管。
	if form.Get("limit") != "200" || form.Get("offset") != "0" {
		t.Fatalf("paging = %v", form)
	}
	if form.Get("workflow_type") != "2" {
		t.Fatalf("workflow_type = %q", form.Get("workflow_type"))
	}
	if form.Get("search") != "" {
		t.Fatalf("search = %q, want empty during cross-field scan", form.Get("search"))
	}
}

func TestWorkflowTodosLimitRules(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	wfCall(t, service, "archery/workflowTodos", map[string]any{"limit": 500, "offset": -5})
	form := fake.Form("/workflow/list/")
	if form.Get("limit") != "200" {
		t.Fatalf("limit should clamp to 200, got %q", form.Get("limit"))
	}
	if form.Get("offset") != "0" {
		t.Fatalf("offset should clamp to 0, got %q", form.Get("offset"))
	}
	// 不传类型等价于「全部」，且必须显式带 workflow_type=0（Archery 直接 int() 转换）。
	if form.Get("workflow_type") != "0" {
		t.Fatalf("workflow_type should default to 0, got %q", form.Get("workflow_type"))
	}
}

func TestWorkflowTodoTargetResolvesSqlWorkflow(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodoTarget", map[string]any{"auditId": 118})
	target := wfObject(t, payload["target"])
	if wfNumber(t, target["auditId"]) != 118 {
		t.Fatalf("auditId = %v", target["auditId"])
	}
	if wfNumber(t, target["workflowId"]) != 5329 {
		t.Fatalf("workflowId = %v", target["workflowId"])
	}
	if wfNumber(t, target["workflowType"]) != 2 {
		t.Fatalf("workflowType = %v", target["workflowType"])
	}
}

func TestWorkflowTodoTargetResolvesPrivilegeAndArchive(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	cases := []struct {
		auditID  int
		wantID   float64
		wantType float64
	}{
		{auditID: 117, wantID: 40, wantType: 1},
		{auditID: 116, wantID: 9, wantType: 3},
	}
	for _, tc := range cases {
		payload := wfCall(t, service, "archery/workflowTodoTarget", map[string]any{"auditId": tc.auditID})
		target := wfObject(t, payload["target"])
		if wfNumber(t, target["workflowId"]) != tc.wantID {
			t.Fatalf("audit %d workflowId = %v, want %v", tc.auditID, target["workflowId"], tc.wantID)
		}
		if wfNumber(t, target["workflowType"]) != tc.wantType {
			t.Fatalf("audit %d workflowType = %v, want %v", tc.auditID, target["workflowType"], tc.wantType)
		}
	}
}

func TestWorkflowTodoTargetUnresolved(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, false)

	if err := wfCallErr(t, service, "archery/workflowTodoTarget", map[string]any{"auditId": 0}); err.Code != -32602 {
		t.Fatalf("expected auditId validation error, got %+v", err)
	}
	err := wfCallErr(t, service, "archery/workflowTodoTarget", map[string]any{"auditId": 999})
	if err.Code != -32000 {
		t.Fatalf("expected server error for missing workflow, got %+v", err)
	}
}

// 待办列表只读：不写任何数据，只读连接必须放行。
func TestWorkflowTodosAllowedInReadOnly(t *testing.T) {
	fake := newWorkflowFake(t)
	service := wfConnect(t, fake, true)

	wfCall(t, service, "archery/workflowTodos", map[string]any{"limit": 20})
	wfCall(t, service, "archery/workflowTodoTarget", map[string]any{"auditId": 118})
}

func TestWorkflowTodosFiltersByApplicant(t *testing.T) {
	fake := newWorkflowFake(t)
	wfSetAuditRows(fake, wfAuditRows())
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
		"limit": 20, "offset": 0, "applicant": "廖",
	})
	page := wfObject(t, payload["page"])
	if wfNumber(t, page["total"]) != 2 {
		t.Fatalf("total = %v, want 2", page["total"])
	}
	rows := wfList(t, page["rows"])
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	for _, row := range rows {
		if wfObject(t, row)["applicant"] != "廖思源" {
			t.Fatalf("unexpected applicant: %v", wfObject(t, row)["applicant"])
		}
	}
	// 额外筛选走全量扫描：服务端 search 必须留空，否则会按标题先过滤掉申请人匹配行。
	form := fake.Form("/workflow/list/")
	if form.Get("search") != "" {
		t.Fatalf("search = %q, want empty during filtered scan", form.Get("search"))
	}
	if form.Get("limit") != "200" {
		t.Fatalf("scan limit = %q, want 200", form.Get("limit"))
	}
}

func TestWorkflowTodosFiltersByAuditID(t *testing.T) {
	fake := newWorkflowFake(t)
	wfSetAuditRows(fake, wfAuditRows())
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
		"limit": 20, "offset": 0, "auditId": 119,
	})
	page := wfObject(t, payload["page"])
	if wfNumber(t, page["total"]) != 1 {
		t.Fatalf("total = %v, want 1", page["total"])
	}
	rows := wfList(t, page["rows"])
	if len(rows) != 1 || wfNumber(t, wfObject(t, rows[0])["auditId"]) != 119 {
		t.Fatalf("rows = %v, want only audit 119", rows)
	}
}

func TestWorkflowTodosFiltersByCreatedDateRange(t *testing.T) {
	fake := newWorkflowFake(t)
	wfSetAuditRows(fake, wfAuditRows())
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
		"limit": 20, "offset": 0,
		"createdFrom": "2026-11-04", "createdTo": "2026-11-05",
	})
	page := wfObject(t, payload["page"])
	if wfNumber(t, page["total"]) != 2 {
		t.Fatalf("total = %v, want 2", page["total"])
	}
	rows := wfList(t, page["rows"])
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
}

func TestWorkflowTodosKeywordMatchesTitleAuditIDAndApplicant(t *testing.T) {
	cases := []struct {
		name   string
		search string
		wantID float64
	}{
		{name: "title", search: "车辆", wantID: 118},
		{name: "audit id", search: "119", wantID: 119},
		{name: "applicant", search: "喻量", wantID: 117},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newWorkflowFake(t)
			wfSetAuditRows(fake, wfAuditRows())
			service := wfConnect(t, fake, false)

			payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
				"limit": 20, "offset": 0, "search": tc.search,
			})
			page := wfObject(t, payload["page"])
			if wfNumber(t, page["total"]) != 1 {
				t.Fatalf("total = %v, want 1", page["total"])
			}
			rows := wfList(t, page["rows"])
			if len(rows) != 1 || wfNumber(t, wfObject(t, rows[0])["auditId"]) != tc.wantID {
				t.Fatalf("rows = %v, want audit %v", rows, tc.wantID)
			}
		})
	}
}

func TestWorkflowTodosFilteredPaginationUsesFilteredTotal(t *testing.T) {
	fake := newWorkflowFake(t)
	wfSetAuditRows(fake, wfAuditRows())
	service := wfConnect(t, fake, false)

	payload := wfCall(t, service, "archery/workflowTodos", map[string]any{
		"limit": 1, "offset": 1, "applicant": "廖",
	})
	page := wfObject(t, payload["page"])
	if wfNumber(t, page["total"]) != 2 {
		t.Fatalf("total = %v, want filtered total 2", page["total"])
	}
	rows := wfList(t, page["rows"])
	if len(rows) != 1 || wfNumber(t, wfObject(t, rows[0])["auditId"]) != 119 {
		t.Fatalf("rows = %v, want second matching audit 119", rows)
	}
}
